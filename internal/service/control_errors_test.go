package service

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/observability"
	"github.com/agm650/TrainPilot-server/internal/sqlite"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/station/simulator"
	"github.com/agm650/TrainPilot-server/internal/store"
)

type noFunctionStation struct{ *simulator.Simulator }

func (s noFunctionStation) Capabilities() station.Capabilities {
	capabilities := s.Simulator.Capabilities()
	capabilities.Functions = 0
	capabilities.MaxFunctionNumber = 0
	return capabilities
}

func TestControlAcquireAndHeartbeatErrors(t *testing.T) {
	ctx := context.Background()
	control, db, _, clk, user, sess := newControlFixture(t)

	viewer := user
	viewer.Role = model.RoleViewer
	if _, err := control.Acquire(ctx, viewer, sess, "loco-bb26001"); err == nil {
		t.Fatal("viewer acquired a locomotive")
	}
	if _, err := control.Acquire(ctx, user, sess, "missing"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing locomotive error=%v", err)
	}
	if _, err := control.Heartbeat(ctx, "missing", sess); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing heartbeat error=%v", err)
	}

	lease, err := control.Acquire(ctx, user, sess, "loco-bb26001")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := control.Heartbeat(ctx, lease.ID, model.Session{ID: "other"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other session heartbeat error=%v", err)
	}
	clk.Advance(time.Second)
	renewed, err := control.Heartbeat(ctx, lease.ID, sess)
	if err != nil {
		t.Fatal(err)
	}
	if renewed.HeartbeatMillis != 5000 || !renewed.RenewedAt.Equal(clk.Now()) || !renewed.ExpiresAt.Equal(clk.Now().Add(15*time.Second)) {
		t.Fatalf("renewed lease=%+v", renewed)
	}
	stored, err := db.GetLease(ctx, lease.ID)
	if err != nil || !stored.RenewedAt.Equal(clk.Now()) {
		t.Fatalf("stored lease=%+v err=%v", stored, err)
	}
}

func TestControlThrottleAndFunctionErrors(t *testing.T) {
	ctx := context.Background()
	control, db, sim, _, user, sess := newControlFixture(t)

	if err := control.Throttle(ctx, user, sess, "loco-bb26001", "missing", -1, station.Forward); err == nil {
		t.Fatal("negative speed accepted")
	}
	if err := control.Throttle(ctx, user, sess, "loco-bb26001", "missing", 101, station.Forward); err == nil {
		t.Fatal("speed above one accepted")
	}
	if err := control.Throttle(ctx, user, sess, "loco-bb26001", "missing", 50, station.Direction("sideways")); !errors.Is(err, ErrValidation) {
		t.Fatalf("invalid direction error=%v", err)
	}
	if err := control.Function(ctx, sess, "loco-bb26001", "missing", -1, true); !errors.Is(err, ErrValidation) {
		t.Fatalf("negative function error=%v", err)
	}
	if err := control.Function(ctx, sess, "loco-bb26001", "missing", 69, true); !errors.Is(err, ErrValidation) {
		t.Fatalf("function above capabilities error=%v", err)
	}
	if err := control.SetTrackPower(ctx, user, true); err != nil {
		t.Fatal(err)
	}
	if err := control.Throttle(ctx, user, sess, "loco-bb26001", "missing", 50, station.Forward); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing lease error=%v", err)
	}
	if err := control.Function(ctx, sess, "loco-bb26001", "missing", 1, true); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing function lease error=%v", err)
	}

	lease, err := control.Acquire(ctx, user, sess, "loco-bb26001")
	if err != nil {
		t.Fatal(err)
	}
	if err := control.Throttle(ctx, user, sess, "other-loco", lease.ID, 50, station.Forward); err == nil {
		t.Fatal("lease used for another locomotive")
	}
	if err := control.Throttle(ctx, user, model.Session{ID: "other"}, "loco-bb26001", lease.ID, 50, station.Forward); err == nil {
		t.Fatal("lease used by another session")
	}
	if err := control.Function(ctx, model.Session{ID: "other"}, "loco-bb26001", lease.ID, 1, true); err == nil {
		t.Fatal("function used by another session")
	}

	if err := sim.Close(); err != nil {
		t.Fatal(err)
	}
	if err := control.Throttle(ctx, user, sess, "loco-bb26001", lease.ID, 50, station.Forward); !errors.Is(err, station.ErrOffline) {
		t.Fatalf("throttle while station offline error=%v", err)
	}
	if err := control.Function(ctx, sess, "loco-bb26001", lease.ID, 1, true); err == nil {
		t.Fatal("function succeeded while station disconnected")
	}
	if err := sim.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	if err := control.Function(ctx, sess, "loco-bb26001", lease.ID, 1, true); err != nil {
		t.Fatal(err)
	}
	if !sim.Loco(2601).Functions[1] {
		t.Fatal("function state was not recorded")
	}

	if err := db.ReleaseLease(ctx, lease.ID, sess.ID, "test"); err != nil {
		t.Fatal(err)
	}
	if err := control.Throttle(ctx, user, sess, "loco-bb26001", lease.ID, 50, station.Forward); err == nil {
		t.Fatal("released lease used for throttle")
	}
	if err := control.Function(ctx, sess, "loco-bb26001", lease.ID, 1, false); err == nil {
		t.Fatal("released lease used for function")
	}
}

func TestControlRejectsFunctionsWhenStationHasNoFunctionCapability(t *testing.T) {
	sim := simulator.New()
	if err := sim.Connect(context.Background()); err != nil {
		t.Fatal(err)
	}
	control, _, _, _, _ := newControlFixtureWithStation(t, noFunctionStation{sim})
	if err := control.Function(context.Background(), model.Session{ID: "session-1"}, "loco-bb26001", "missing", 0, true); !errors.Is(err, ErrValidation) {
		t.Fatalf("function without capability error=%v", err)
	}
}

func TestControlReleaseErrorsAndStopFailure(t *testing.T) {
	ctx := context.Background()
	control, db, sim, _, user, sess := newControlFixture(t)

	if err := control.Release(ctx, "missing", sess); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing release error=%v", err)
	}
	lease, err := control.Acquire(ctx, user, sess, "loco-bb26001")
	if err != nil {
		t.Fatal(err)
	}
	if err := control.Release(ctx, lease.ID, model.Session{ID: "other"}); err == nil {
		t.Fatal("other session released lease")
	}
	if err := sim.Close(); err != nil {
		t.Fatal(err)
	}
	err = control.Release(ctx, lease.ID, sess)
	if err == nil || !strings.Contains(err.Error(), "stop command failed") {
		t.Fatalf("stop failure error=%v", err)
	}
	stored, getErr := db.GetLease(ctx, lease.ID)
	if getErr != nil {
		t.Fatal(getErr)
	}
	if stored.State != model.LeaseStopping || stored.ReleaseReason != "client_release" || stored.ReleaseAfter != nil {
		t.Fatalf("lease after failed stop=%+v", stored)
	}
}

type rejectZeroSpeed struct {
	*simulator.Simulator
	fail      bool
	afterStop func()
}

func (d *rejectZeroSpeed) SetLocoSpeed(ctx context.Context, address int, speed float64, dir station.Direction) error {
	if speed == 0 && d.fail {
		return errors.New("injected STOP failure")
	}
	err := d.Simulator.SetLocoSpeed(ctx, address, speed, dir)
	if err == nil && speed == 0 && d.afterStop != nil {
		d.afterStop()
	}
	return err
}

func TestFailedStopSurvivesSweepAndRestart(t *testing.T) {
	for _, expiry := range []bool{false, true} {
		ctx := context.Background()
		d := &rejectZeroSpeed{Simulator: simulator.New(), fail: true}
		if err := d.Connect(ctx); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "control.db")
		c, db, clk, user, sess := newControlFixtureWithDatabase(t, d, path)
		if err := c.SetTrackPower(ctx, user, true); err != nil {
			t.Fatal(err)
		}
		l, err := c.Acquire(ctx, user, sess, "loco-bb26001")
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Throttle(ctx, user, sess, l.LocomotiveID, l.ID, 40, station.Forward); err != nil {
			t.Fatal(err)
		}
		if expiry {
			clk.Advance(c.leaseTTL)
			c.Sweep(ctx)
		} else if err := c.Release(ctx, l.ID, sess); err == nil {
			t.Fatal("failed STOP accepted")
		}
		clk.Advance(c.stopGrace + time.Second)
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		db, err = store.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		c = NewControlService(db, d, c.events, clk, c.leaseTTL, c.stopGrace, c.monitor)
		c.Sweep(ctx)
		if _, err := c.Acquire(ctx, user, sess, l.LocomotiveID); !errors.Is(err, store.ErrConflict) {
			t.Fatalf("reacquisition after failed STOP = %v", err)
		}
		if d.Loco(2601).Speed != 0.4 {
			t.Fatal("expected locomotive still moving")
		}
		d.fail = false
		c.Sweep(ctx)
		if d.Loco(2601).Speed != 0 {
			t.Fatal("STOP was not retried")
		}
		stored, err := db.GetLease(ctx, l.ID)
		if err != nil || stored.State != model.LeaseStopping || stored.ReleaseAfter == nil || !stored.ReleaseAfter.Equal(clk.Now().Add(c.stopGrace)) {
			t.Fatalf("after STOP: %+v, %v", stored, err)
		}
		clk.Advance(c.stopGrace)
		c.Sweep(ctx)
		if _, err := c.Acquire(ctx, user, sess, l.LocomotiveID); err != nil {
			t.Fatal(err)
		}
	}
}

func TestControlStartAndCloseAreSafe(t *testing.T) {
	control, _, _, _, _, _ := newControlFixture(t)
	control.Start()
	control.Close()
	control.Close()
}

func TestStorageStopRetriesOfflineAndReconcilesLiveLease(t *testing.T) {
	ctx := context.Background()
	c, db, sim, clk, user, sess := newControlFixture(t)
	l, err := c.Acquire(ctx, user, sess, "loco-bb26001")
	if err != nil {
		t.Fatal(err)
	}
	// Rename on the disposable DB to exercise the actual read error and recovery.
	if _, err := db.DB.ExecContext(ctx, "ALTER TABLE control_leases RENAME TO inaccessible_leases"); err != nil {
		t.Fatal(err)
	}
	if err := sim.Close(); err != nil {
		t.Fatal(err)
	}
	err = c.Sweep(ctx)
	if !errors.Is(err, ErrStorageUnavailable) || !errors.Is(err, station.ErrOffline) {
		t.Fatalf("offline sweep = %v", err)
	}
	if sim.Snapshot().EmergencyStop {
		t.Fatal("untransmitted STOP reported")
	}
	if _, err := db.DB.ExecContext(ctx, "ALTER TABLE inaccessible_leases RENAME TO control_leases"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Heartbeat(ctx, l.ID, sess); !errors.Is(err, ErrStorageUnavailable) {
		t.Fatalf("heartbeat during recovery = %v", err)
	}
	if err := sim.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.Sweep(ctx); !errors.Is(err, ErrStorageUnavailable) || !sim.Snapshot().EmergencyStop {
		t.Fatalf("retry = %v", err)
	}
	if err := c.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	stored, err := db.GetLease(ctx, l.ID)
	if err != nil || stored.State != model.LeaseStopping {
		t.Fatalf("reconciled lease = %s, %v", stored.State, err)
	}
	clk.Advance(c.stopGrace)
	if err := c.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	stored, err = db.GetLease(ctx, l.ID)
	if err != nil || stored.State != model.LeaseReleased || !sim.Snapshot().EmergencyStop {
		t.Fatal("lease release or emergency interlock incorrect")
	}
}

func TestStorageContentionInhibitsBeforeEmergencyStop(t *testing.T) {
	ctx := context.Background()
	c, db, sim, clk, user, sess := newControlFixture(t)
	metrics := observability.New(":memory:")
	c.SetMetrics(metrics)
	if err := c.SetTrackPower(ctx, user, true); err != nil {
		t.Fatal(err)
	}
	l, err := c.Acquire(ctx, user, sess, "loco-bb26001")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Throttle(ctx, user, sess, l.LocomotiveID, l.ID, 40, station.Forward); err != nil {
		t.Fatal(err)
	}
	lock := func() func() {
		entered, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
		go func() {
			done <- db.DB.WithTransaction(ctx, func(*sqlite.Tx) error { close(entered); <-release; return nil })
		}()
		<-entered
		return func() {
			close(release)
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		}
	}
	unlock := lock()
	err = c.Sweep(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		unlock()
		t.Fatalf("probe result %v", err)
	}
	if _, err := c.Heartbeat(ctx, l.ID, sess); !errors.Is(err, ErrStorageUnavailable) {
		unlock()
		t.Fatalf("heartbeat was not inhibited: %v", err)
	}
	unlock()
	if sim.Snapshot().EmergencyStop {
		t.Fatal("transient contention triggered STOP")
	}
	if err := c.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Heartbeat(ctx, l.ID, sess); err != nil {
		t.Fatal(err)
	}
	if sim.Loco(2601).Speed != 0.4 {
		t.Fatal("transient contention stopped an active lease")
	}
	unlock = lock()
	err = c.Sweep(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		unlock()
		t.Fatalf("probe result %v", err)
	}
	clk.Advance(storageTimeoutBudget)
	started := time.Now()
	err = c.Sweep(ctx)
	t.Logf("persistent DB contention probe to STOP result: %v", time.Since(started))
	unlock()
	if !errors.Is(err, ErrStorageUnavailable) || !sim.Snapshot().EmergencyStop || sim.Loco(2601).Speed != 0 {
		t.Fatalf("persistent contention did not stop: %v", err)
	}
	if !strings.Contains(scrapeServiceMetrics(t, metrics), `trainpilot_safety_completion_seconds_count{operation="storage_stop",result="success"} 1`) {
		t.Fatal("storage STOP latency metric missing")
	}
}

func TestTransmittedStopPublishesEvenWhenLeaseExpiresDuringWrite(t *testing.T) {
	ctx := context.Background()
	d := &rejectZeroSpeed{Simulator: simulator.New()}
	if err := d.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	c, db, clk, user, sess := newControlFixtureWithStation(t, d)
	if err := c.SetTrackPower(ctx, user, true); err != nil {
		t.Fatal(err)
	}
	l, err := c.Acquire(ctx, user, sess, "loco-bb26001")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Throttle(ctx, user, sess, l.LocomotiveID, l.ID, 40, station.Forward); err != nil {
		t.Fatal(err)
	}
	before, err := db.GetLease(ctx, l.ID)
	if err != nil {
		t.Fatal(err)
	}
	d.afterStop = func() { clk.Set(before.ExpiresAt) }
	ch, unsub := c.events.Subscribe(8)
	defer unsub()
	if err := c.Throttle(ctx, user, sess, l.LocomotiveID, l.ID, 0, station.Forward); err != nil {
		t.Fatalf("transmitted STOP: %v", err)
	}
	if d.Loco(2601).Speed != 0 {
		t.Fatal("STOP missing")
	}
	select {
	case event := <-ch:
		if event.Type != "locomotive.speed.changed" {
			t.Fatalf("event = %s", event.Type)
		}
	default:
		t.Fatal("STOP event missing")
	}
	after, err := db.GetLease(ctx, l.ID)
	if err != nil || !after.ExpiresAt.Equal(before.ExpiresAt) {
		t.Fatal("expired lease renewed")
	}
}
