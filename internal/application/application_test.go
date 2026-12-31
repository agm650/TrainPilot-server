package application

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/config"
	"github.com/agm650/TrainPilot-server/internal/maintenance"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/station/simulator"
	"github.com/agm650/TrainPilot-server/internal/store"
)

type lifecycleStation struct {
	*simulator.Simulator
	connect     func(context.Context) error
	beforeClose func() error
	closes      atomic.Int64
	onSpeed     func(float64)
}

func (s *lifecycleStation) SetLocoSpeed(ctx context.Context, address int, speed float64, direction station.Direction) error {
	if s.onSpeed != nil {
		s.onSpeed(speed)
	}
	return s.Simulator.SetLocoSpeed(ctx, address, speed, direction)
}

func (s *lifecycleStation) Connect(ctx context.Context) error {
	if s.connect != nil {
		return s.connect(ctx)
	}
	return s.Simulator.Connect(ctx)
}
func (s *lifecycleStation) Close() error {
	s.closes.Add(1)
	var err error
	if s.beforeClose != nil {
		err = s.beforeClose()
	}
	return errors.Join(err, s.Simulator.Close())
}
func fixture(t *testing.T, cfg config.Config) (*Application, *store.Store, *lifecycleStation) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "lifecycle.db"))
	if err != nil {
		t.Fatal(err)
	}
	st := &lifecycleStation{Simulator: simulator.New()}
	st.beforeClose = func() error { _, err := db.UserCount(context.Background()); return err }
	a, err := New(cfg, Dependencies{Store: db, Station: st})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := a.Close(ctx); err != nil {
			t.Error(err)
		}
	})
	return a, db, st
}

func TestApplicationCyclesWaitForConsumersBeforeClosingResources(t *testing.T) {
	for i := 0; i < 3; i++ {
		a, db, st := fixture(t, config.Default())
		if a.Railway.Coordinator() != a.Signals.Coordinator() {
			t.Fatal("production services have separate coordinators")
		}
		if err := a.Start(context.Background()); err != nil {
			t.Fatal(err)
		}
		entered, release := make(chan struct{}), make(chan struct{})
		a.SetDrainer(func(context.Context) error {
			close(entered)
			<-release
			_, err := db.UserCount(context.Background())
			return err
		})
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := a.Close(ctx); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		<-entered
		if st.closes.Load() != 0 {
			t.Fatal("station closed before consumers")
		}
		if _, err := db.UserCount(context.Background()); err != nil {
			t.Fatal("store closed before consumers", err)
		}
		close(release)
		if err := a.Close(context.Background()); err != nil {
			t.Fatal(err)
		}
		if err := a.Close(context.Background()); err != nil {
			t.Fatal(err)
		}
		if st.closes.Load() != 1 {
			t.Fatal("station closed more than once")
		}
		if a.Control.WorkerReady() || a.Signals.WorkerReady() {
			t.Fatal("workers still ready after shutdown")
		}
		if _, err := db.UserCount(context.Background()); err == nil {
			t.Fatal("store remained open")
		}
		if err := a.Start(context.Background()); err == nil {
			t.Fatal("closed application restarted")
		}
	}
}

func TestApplicationPartialStartFailuresReleaseResources(t *testing.T) {
	for _, point := range []string{"connect", "configure", "signal_reload"} {
		t.Run(point, func(t *testing.T) {
			cfg := config.Default()
			if point == "configure" {
				cfg.Station.DCCEXTurnoutMode = station.AccessoryControlDeclared
			}
			a, db, st := fixture(t, cfg)
			switch point {
			case "connect":
				st.connect = func(context.Context) error { return station.ErrOffline }
			case "signal_reload":
				// Reload must propagate a real SQL failure after feedback/control start.
				if _, err := db.DB.ExecContext(context.Background(), "DROP TABLE signals"); err != nil {
					t.Fatal(err)
				}
			}
			if err := a.Start(context.Background()); err == nil {
				t.Fatal("failure not propagated")
			}
			if err := a.Close(context.Background()); err != nil {
				t.Fatal(err)
			}
			if st.closes.Load() != 1 || a.Control.WorkerReady() || a.Signals.WorkerReady() {
				t.Fatal("partial startup leaked resources")
			}
		})
	}
}

func TestApplicationCloseCancelsPartialConnect(t *testing.T) {
	a, _, st := fixture(t, config.Default())
	entered := make(chan struct{})
	st.connect = func(ctx context.Context) error { close(entered); <-ctx.Done(); return ctx.Err() }
	started := make(chan error, 1)
	go func() { started <- a.Start(context.Background()) }()
	<-entered
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := a.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-started; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

type startupBackup struct{ entered, release chan struct{} }

func (b startupBackup) BeforePurge(ctx context.Context, _ time.Time) (string, error) {
	close(b.entered)
	select {
	case <-b.release:
		return "", errors.New("injected backup failure")
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func TestApplicationProcessesPendingStopWhileStartupBackupIsBlocked(t *testing.T) {
	cfg := config.Default()
	cfg.Control.MonitorPeriod = 10 * time.Millisecond
	a, db, st := fixture(t, cfg)
	ctx := context.Background()
	old := time.Now().UTC().Add(-30 * 24 * time.Hour)
	if err := db.CreateUser(ctx, model.User{ID: "operator", Username: "operator", Role: model.RoleAdministrator, Enabled: true, CreatedAt: old, UpdatedAt: old}, "hash"); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateSession(ctx, model.Session{ID: "session", UserID: "operator", ClientID: "client", AccessHash: "a", RefreshHash: "r", AccessExpiry: old, RefreshExpiry: old, CreatedAt: old, LastSeenAt: old}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateLocomotive(ctx, model.Locomotive{ID: "loco", Name: "loco", DCCAddress: 3, AddressKind: "short", SpeedSteps: 128}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateLease(ctx, model.ControlLease{ID: "lease", LocomotiveID: "loco", UserID: "operator", SessionID: "session", State: model.LeaseStopping, AcquiredAt: old, RenewedAt: old, ExpiresAt: old}); err != nil {
		t.Fatal(err)
	}
	if err := db.AddAudit(ctx, store.AuditEvent{ID: "old-audit", OccurredAt: old, ActorType: "system", Action: "test"}); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{}, 1)
	st.onSpeed = func(speed float64) {
		if speed == 0 {
			select {
			case stop <- struct{}{}:
			default:
			}
		}
	}
	b := startupBackup{make(chan struct{}), make(chan struct{})}
	var release sync.Once
	t.Cleanup(func() { release.Do(func() { close(b.release) }) })
	var err error
	a.Maintenance, err = maintenance.New(cfg.Maintenance, db, a.Auth.SessionReferences(), b, clock.Real{}, time.Local, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan error, 1)
	go func() { started <- a.Start(ctx) }()
	deadline := time.NewTimer(10 * time.Second)
	defer deadline.Stop()
	select {
	case <-b.entered:
	case err := <-started:
		t.Fatal("backup not entered", err)
	case <-deadline.C:
		t.Fatal("backup not entered")
	}
	select {
	case <-stop:
	case <-deadline.C:
		t.Fatal("pending STOP was blocked by the startup backup")
	}
	select {
	case err := <-started:
		t.Fatal("startup completed before backup release", err)
	default:
	}
	release.Do(func() { close(b.release) })
	if err := <-started; err != nil {
		t.Fatal(err)
	}
	if _, err := db.SessionByID(ctx, "session"); err != nil {
		t.Fatal("failed backup deleted safety session", err)
	}
}
