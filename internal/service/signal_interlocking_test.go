package service

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/store"
)

func manualRoutedSignalFixture(t *testing.T, slow bool) (*SignalService, *signalOpeningDriver) {
	t.Helper()
	ctx := context.Background()
	db, sim, bus := signalServiceFixture(t)
	l, err := db.ExportLayout(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// A restart must exercise persistent storage. Canceling a SQLite read can
	// retire its connection; a private :memory: database has no file to reopen.
	db, err = store.Open(filepath.Join(t.TempDir(), "routes.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	l.Routes = []model.RouteDefinition{{ID: "forward", Name: "Forward", EntryNodeID: "a", ExitNodeID: "b", BlockIDs: []string{"block"}, ConflictRouteIDs: []string{"reverse"}}, {ID: "reverse", Name: "Reverse", EntryNodeID: "b", ExitNodeID: "a", BlockIDs: []string{"block"}, ConflictRouteIDs: []string{"forward"}}}
	l.Signals[0].Routes = []model.SignalRouteBinding{{RouteID: "forward", Downstream: l.Signals[0].Downstream}}
	l.Signals[0].Downstream = model.SignalDownstream{}
	if err := db.ImportLayout(ctx, l, true); err != nil {
		t.Fatal(err)
	}
	o := signalOccupancyFixture(t, db, bus)
	signalObserveBlock(t, o, model.OccupancyFree, 1)
	_ = sim.SetTrackPower(ctx, true)
	driver := &signalOpeningDriver{Simulator: sim, entered: make(chan struct{}, 1), fail: !slow}
	var s *SignalService
	if slow {
		s = NewSignalService(db, driver, bus, o)
	} else {
		s = NewSignalService(db, sim, bus, o)
	}
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	awaitSignal(t, s, func(v model.SignalState) bool { return v.CommandedAspect != nil && !v.Pending })
	return s, driver
}

func TestManualSignalRespectsRouteLocksAndDoesNotReplay(t *testing.T) {
	s, driver := manualRoutedSignalFixture(t, false)
	ctx := context.Background()
	if err := s.CommandAspect(ctx, signalDispatcher, "s1", "VL"); !errors.Is(err, ErrSignalUnsafe) {
		t.Fatal("idle route bypassed", err)
	}
	if err := s.coordinator.MutateRouting(func() error { return sqliteFixtureRepository(s.store).ReserveRoute(ctx, "reverse", "owner") }); err != nil {
		t.Fatal(err)
	}
	if err := s.coordinator.MutateRouting(func() error { return sqliteFixtureRepository(s.store).ActivateRoute(ctx, "reverse", "owner") }); err != nil {
		t.Fatal(err)
	}
	if err := s.CommandAspect(ctx, signalDispatcher, "s1", "VL"); !errors.Is(err, ErrSignalUnsafe) {
		t.Fatal("reverse route bypassed", err)
	}
	if err := s.CommandAspect(ctx, signalDispatcher, "s1", "S"); err != nil {
		t.Fatal("stop blocked", err)
	}
	if err := s.coordinator.MutateRouting(func() error { return sqliteFixtureRepository(s.store).ReleaseRoute(ctx, "reverse", "owner") }); err != nil {
		t.Fatal(err)
	}
	if err := s.coordinator.MutateRouting(func() error { return sqliteFixtureRepository(s.store).ReserveRoute(ctx, "forward", "owner") }); err != nil {
		t.Fatal(err)
	}
	if err := s.coordinator.MutateRouting(func() error { return sqliteFixtureRepository(s.store).ActivateRoute(ctx, "forward", "owner") }); err != nil {
		t.Fatal(err)
	}
	s.notify()
	awaitSignal(t, s, func(v model.SignalState) bool {
		return !v.Pending && v.CommandedAspect != nil && *v.CommandedAspect == "S" && v.Synchronized
	})
	if err := s.CommandAspect(ctx, signalDispatcher, "s1", "VL"); err != nil {
		t.Fatal(err)
	}
	if err := s.coordinator.MutateRouting(func() error { return sqliteFixtureRepository(s.store).ReleaseRoute(ctx, "forward", "owner") }); err != nil {
		t.Fatal(err)
	}
	s.notify()
	awaitSignal(t, s, func(v model.SignalState) bool {
		return !v.Pending && v.CommandedAspect != nil && *v.CommandedAspect == "S"
	})
	before := len(driver.ExtendedAccessoryCommands())
	if err := s.coordinator.MutateRouting(func() error { return sqliteFixtureRepository(s.store).ReserveRoute(ctx, "forward", "owner") }); err != nil {
		t.Fatal(err)
	}
	if err := s.coordinator.MutateRouting(func() error { return sqliteFixtureRepository(s.store).ActivateRoute(ctx, "forward", "owner") }); err != nil {
		t.Fatal(err)
	}
	s.reconcile()
	for _, c := range driver.ExtendedAccessoryCommands()[before:] {
		if c.Command.Aspect == 16 {
			t.Fatal("old manual green replayed")
		}
	}
	state, _ := s.State("s1")
	if state.DesiredAspect != "S" {
		t.Fatal(state)
	}
	s.Close()
	restarted := NewSignalService(s.store, driver.Simulator, s.events, s.occupancy)
	if err := restarted.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(restarted.Close)
	awaitSignal(t, restarted, func(v model.SignalState) bool { return v.CommandedAspect != nil && !v.Pending })
	state, _ = restarted.State("s1")
	if state.DesiredAspect != "S" || *state.CommandedAspect != "S" {
		t.Fatal("restart replayed manual target", state)
	}
}

func TestSignalModeChangePreemptsConcurrentOpening(t *testing.T) {
	s, driver := manualRoutedSignalFixture(t, true)
	ctx := context.Background()
	if err := s.coordinator.MutateRouting(func() error { return sqliteFixtureRepository(s.store).ReserveRoute(ctx, "forward", "owner") }); err != nil {
		t.Fatal(err)
	}
	if err := s.coordinator.MutateRouting(func() error { return sqliteFixtureRepository(s.store).ActivateRoute(ctx, "forward", "owner") }); err != nil {
		t.Fatal(err)
	}
	s.notify()
	awaitSignal(t, s, func(v model.SignalState) bool { return !v.Pending && v.Synchronized })
	result := make(chan error, 1)
	go func() { result <- s.CommandAspect(ctx, signalDispatcher, "s1", "VL") }()
	select {
	case <-driver.entered:
	case <-time.After(time.Second):
		t.Fatal("opening not started")
	}
	if err := s.SetMode(ctx, signalDispatcher, "s1", model.SignalModeAutomatic); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("superseded command succeeded")
		}
	case <-time.After(time.Second):
		t.Fatal("mode change failed to preempt")
	}
	d, err := s.store.Signal(ctx, "s1")
	if err != nil || d.Mode != model.SignalModeAutomatic {
		t.Fatal(d, err)
	}
	awaitAuditDrain(t, sqliteFixtureRepository(s.store))
	var audits int
	if err := sqliteFixtureRepository(s.store).DB.QueryRowContext(ctx, `SELECT count(*) FROM audit_events WHERE actor_id=? AND action='signal.mode' AND json_extract(details_json,'$.phase')='result'`, signalDispatcher.ID).Scan(&audits); err != nil || audits != 1 {
		t.Fatal("mode actor/result missing", audits, err)
	}
}

func TestFixedManualSignalCannotOpenAgainstActiveRoute(t *testing.T) {
	s, _ := manualRoutedSignalFixture(t, false)
	ctx := context.Background()
	d, err := s.store.Signal(ctx, "s1")
	if err != nil {
		t.Fatal(err)
	}
	d.Downstream = d.Routes[0].Downstream
	d.Routes = nil
	if err := sqliteFixtureRepository(s.store).UpdateSignal(ctx, d); err != nil {
		t.Fatal(err)
	}
	if err := s.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.coordinator.MutateRouting(func() error { return sqliteFixtureRepository(s.store).ReserveRoute(ctx, "reverse", "owner") }); err != nil {
		t.Fatal(err)
	}
	if err := s.coordinator.MutateRouting(func() error { return sqliteFixtureRepository(s.store).ActivateRoute(ctx, "reverse", "owner") }); err != nil {
		t.Fatal(err)
	}
	s.notify()
	awaitSignal(t, s, func(v model.SignalState) bool {
		return !v.Pending && v.CommandedAspect != nil && v.InhibitedReason == "route_protected"
	})
	if err := s.CommandAspect(ctx, signalDispatcher, "s1", "VL"); !errors.Is(err, ErrSignalUnsafe) {
		t.Fatal("opposing fixed signal opened", err)
	}
}

func TestRouteReleasePreemptsInflightManualOpening(t *testing.T) {
	s, driver := manualRoutedSignalFixture(t, true)
	ctx := context.Background()
	if err := s.coordinator.MutateRouting(func() error { return sqliteFixtureRepository(s.store).ReserveRoute(ctx, "forward", "owner") }); err != nil {
		t.Fatal(err)
	}
	if err := s.coordinator.MutateRouting(func() error { return sqliteFixtureRepository(s.store).ActivateRoute(ctx, "forward", "owner") }); err != nil {
		t.Fatal(err)
	}
	s.notify()
	awaitSignal(t, s, func(v model.SignalState) bool { return !v.Pending && v.Synchronized })
	result := make(chan error, 1)
	go func() { result <- s.CommandAspect(ctx, signalDispatcher, "s1", "VL") }()
	select {
	case <-driver.entered:
	case <-time.After(time.Second):
		t.Fatal("opening did not enter transport")
	}
	released := make(chan error, 1)
	railway := NewRailwayService(sqliteFixtureRepository(s.store), driver, s.events)
	railway.SetCoordinator(s.Coordinator())
	routes := NewRouteService(sqliteFixtureRepository(s.store), railway, s.events)
	go func() {
		released <- routes.Release(ctx, model.Session{ID: "owner"}, "forward")
	}()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) && !errors.Is(err, ErrSafetyPreempted) {
			t.Fatal("opening must be preempted by release, not expire its transport timeout", err)
		}
	case <-time.After(time.Second):
		t.Fatal("route mutation did not preempt opening")
	}
	select {
	case err := <-released:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("release blocked")
	}
	s.notify()
	awaitSignal(t, s, func(v model.SignalState) bool {
		return !v.Pending && v.CommandedAspect != nil && *v.CommandedAspect == "S"
	})
}
