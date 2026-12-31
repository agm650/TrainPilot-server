package application

import (
	"context"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/config"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/station/simulator"
	"github.com/agm650/TrainPilot-server/internal/store"
)

type lifecycleStation struct {
	*simulator.Simulator
	connect     func(context.Context) error
	beforeClose func() error
	closes      atomic.Int64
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
