package service

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/station/simulator"
	"github.com/agm650/TrainPilot-server/internal/store"
)

func newRouteFixture(t *testing.T) (*RouteService, *RailwayService, *store.Store, *simulator.Simulator, *events.Bus) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	db, err := store.Open(filepath.Join(t.TempDir(), "fixture.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.SeedDemo(ctx); err != nil {
		t.Fatal(err)
	}
	sim := simulator.New()
	if err := sim.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	bus := events.New()
	railway := NewRailwayService(db, sim, bus)
	railway.StartFeedback(ctx)
	return NewRouteService(db, railway, bus), railway, db, sim, bus
}

func setRouteOccupancy(t *testing.T, railway *RailwayService, state model.OccupancyState, sequence uint64) {
	t.Helper()
	for _, sensorID := range []string{"1", "2"} {
		if err := railway.OccupancyService().Observe(context.Background(), model.OccupancyObservation{
			ProviderID: "simulator", SensorID: sensorID, State: state, Sequence: sequence,
			ObservedAt: time.Now().UTC(),
		}); err != nil {
			t.Fatal(err)
		}
	}
}

func setBlockAOccupancy(t *testing.T, railway *RailwayService, state model.OccupancyState, sequence uint64) {
	t.Helper()
	if err := railway.OccupancyService().Observe(context.Background(), model.OccupancyObservation{
		ProviderID: "simulator", SensorID: "1", State: state, Sequence: sequence,
		ObservedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRouteReserveValidationAndConflict(t *testing.T) {
	ctx := context.Background()
	routes, railway, _, _, bus := newRouteFixture(t)
	viewer := model.User{Role: model.RoleViewer}
	dispatcher := model.User{Role: model.RoleDispatcher}
	sess := model.Session{ID: "session-1"}

	if list, err := routes.List(ctx); err != nil || len(list) != 1 {
		t.Fatalf("routes len=%d err=%v", len(list), err)
	}
	if err := routes.Reserve(ctx, viewer, sess, "route-a-b"); err == nil {
		t.Fatal("viewer reserved a route")
	}
	setRouteOccupancy(t, railway, model.OccupancyFree, 1)
	setBlockAOccupancy(t, railway, model.OccupancyOccupied, 2)
	if err := routes.Reserve(ctx, dispatcher, sess, "route-a-b"); !errors.Is(err, ErrRouteOccupied) {
		t.Fatalf("occupied route error=%v", err)
	}
	setBlockAOccupancy(t, railway, model.OccupancyFree, 3)

	ch, unsubscribe := bus.Subscribe(2)
	defer unsubscribe()
	if err := routes.Reserve(ctx, dispatcher, sess, "route-a-b"); err != nil {
		t.Fatal(err)
	}
	if event := <-ch; event.Type != "route.reserved" {
		t.Fatalf("event=%+v", event)
	}
	if err := routes.Reserve(ctx, dispatcher, model.Session{ID: "session-2"}, "route-a-b"); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("second reservation error=%v", err)
	}
	if err := routes.Reserve(ctx, dispatcher, sess, "missing"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing route error=%v", err)
	}
}

func TestRouteActiveConflict(t *testing.T) {
	ctx := context.Background()
	routes, railway, db, _, _ := newRouteFixture(t)
	setRouteOccupancy(t, railway, model.OccupancyFree, 1)
	dispatcher := model.User{Role: model.RoleDispatcher}
	if _, err := db.DB.ExecContext(ctx, `INSERT INTO routes(id,name,state,reserved_by_session) VALUES('route-conflict','Conflict','reserved','other')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB.ExecContext(ctx, `INSERT INTO route_conflicts(route_id,conflict_route_id) VALUES('route-a-b','route-conflict')`); err != nil {
		t.Fatal(err)
	}
	if err := routes.Reserve(ctx, dispatcher, model.Session{ID: "session-1"}, "route-a-b"); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("conflict error=%v", err)
	}
}

func TestRouteActivateRejectsLateOccupancy(t *testing.T) {
	ctx := context.Background()
	routes, railway, db, sim, bus := newRouteFixture(t)
	setRouteOccupancy(t, railway, model.OccupancyFree, 1)
	setRouteTurnoutRequirement(t, db, "diverging")
	dispatcher := model.User{Role: model.RoleDispatcher}
	sess := model.Session{ID: "session-1"}
	if err := routes.Reserve(ctx, dispatcher, sess, "route-a-b"); err != nil {
		t.Fatal(err)
	}
	setBlockAOccupancy(t, railway, model.OccupancyOccupied, 2)
	events, unsubscribe := bus.Subscribe(8)
	defer unsubscribe()
	beforeAccessories := sim.Snapshot().Accessories

	err := routes.Activate(ctx, dispatcher, sess, "route-a-b")
	if !errors.Is(err, ErrRouteOccupied) {
		t.Fatalf("activation error=%v", err)
	}
	assertRouteState(t, db, "reserved", sess.ID)
	assertNoAccessoryCommand(t, beforeAccessories, sim.Snapshot().Accessories)
	assertNoRouteActivated(t, events)
}

type routeAccessoryHook struct {
	*simulator.Simulator
	after     func()
	addresses []int
}

func (d *routeAccessoryHook) SetBasicAccessory(ctx context.Context, command station.AccessoryCommand) error {
	if err := d.Simulator.SetBasicAccessory(ctx, command); err != nil {
		return err
	}
	d.addresses = append(d.addresses, command.Address)
	d.after()
	return nil
}

func TestRouteOccupancyDuringTurnoutCommand(t *testing.T) {
	for _, tc := range []struct {
		name  string
		state model.OccupancyState
		want  error
	}{
		{"occupied", model.OccupancyOccupied, ErrRouteOccupied},
		{"unknown", model.OccupancyUnknown, ErrRouteOccupancyUnknown},
		{"cancelled", model.OccupancyFree, context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			db, err := store.Open(filepath.Join(t.TempDir(), "fixture.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if err := db.SeedDemo(ctx); err != nil {
				t.Fatal(err)
			}
			for _, query := range []string{
				"INSERT INTO turnouts(id,name,dcc_address,desired_state,reported_state) VALUES('turnout-2','Second',2,'straight','straight')",
				"INSERT INTO turnout_endpoints(turnout_id,endpoint_id,linear_address,inverted,ordinal) SELECT 'turnout-2',endpoint_id,2,inverted,ordinal FROM turnout_endpoints WHERE turnout_id='turnout-1'",
				"INSERT INTO turnout_positions(turnout_id,position_id,label,ordinal) SELECT 'turnout-2',position_id,label,ordinal FROM turnout_positions WHERE turnout_id='turnout-1'",
				"INSERT INTO turnout_position_endpoints(turnout_id,position_id,endpoint_id,required_position) SELECT 'turnout-2',position_id,endpoint_id,required_position FROM turnout_position_endpoints WHERE turnout_id='turnout-1'",
				"INSERT INTO route_turnouts(route_id,turnout_id,required_state) VALUES('route-a-b','turnout-2','diverging')",
			} {
				if _, err := db.DB.ExecContext(ctx, query); err != nil {
					t.Fatal(err)
				}
			}
			d := &routeAccessoryHook{Simulator: simulator.New()}
			if err := d.Connect(ctx); err != nil {
				t.Fatal(err)
			}
			defer d.Close()
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			bus := events.New()
			railway := NewRailwayService(db, d, bus)
			d.after = func() {
				if tc.want == context.Canceled {
					cancel()
					return
				}
				if len(d.addresses) == 1 {
					setBlockAOccupancy(t, railway, tc.state, 2)
				}
			}
			railway.StartFeedback(ctx)
			routes := NewRouteService(db, railway, bus)
			setRouteOccupancy(t, railway, model.OccupancyFree, 1)
			if _, err := db.DB.ExecContext(ctx, "UPDATE route_turnouts SET required_state='diverging' WHERE route_id='route-a-b'"); err != nil {
				t.Fatal(err)
			}
			user, sess := model.User{Role: model.RoleDispatcher}, model.Session{ID: "owner"}
			if err := routes.Reserve(ctx, user, sess, "route-a-b"); err != nil {
				t.Fatal(err)
			}
			ch, unsub := bus.Subscribe(32)
			defer unsub()
			if err := routes.Activate(ctx, user, sess, "route-a-b"); !errors.Is(err, tc.want) {
				t.Fatalf("activate = %v, want %v", err, tc.want)
			}
			assertRouteState(t, db, "reserved", sess.ID)
			assertNoRouteActivated(t, ch)
			if tc.want != context.Canceled && !reflect.DeepEqual(d.addresses, []int{1, 2}) {
				t.Fatalf("turnout order %v", d.addresses)
			}
		})
	}
}

func TestRouteRejectsUnknownOccupancyWithoutTurnoutCommand(t *testing.T) {
	ctx := context.Background()
	routes, railway, db, sim, bus := newRouteFixture(t)
	setRouteTurnoutRequirement(t, db, "diverging")
	dispatcher := model.User{Role: model.RoleDispatcher}
	sess := model.Session{ID: "session-1"}

	if err := routes.Reserve(ctx, dispatcher, sess, "route-a-b"); !errors.Is(err, ErrRouteOccupancyUnknown) {
		t.Fatalf("startup reserve error=%v", err)
	}
	setRouteOccupancy(t, railway, model.OccupancyFree, 1)
	if err := routes.Reserve(ctx, dispatcher, sess, "route-a-b"); err != nil {
		t.Fatal(err)
	}
	if err := railway.OccupancyService().SetProviderAvailable(ctx, "simulator", false); err != nil {
		t.Fatal(err)
	}
	events, unsubscribe := bus.Subscribe(8)
	defer unsubscribe()
	beforeAccessories := sim.Snapshot().Accessories

	if err := routes.Activate(ctx, dispatcher, sess, "route-a-b"); !errors.Is(err, ErrRouteOccupancyUnknown) {
		t.Fatalf("activation error=%v", err)
	}
	assertRouteState(t, db, "reserved", sess.ID)
	assertNoAccessoryCommand(t, beforeAccessories, sim.Snapshot().Accessories)
	assertNoRouteActivated(t, events)
}

func TestRouteRejectsLowPriorityOccupiedObservation(t *testing.T) {
	ctx := context.Background()
	routes, railway, db, _, _ := newRouteFixture(t)
	setRouteOccupancy(t, railway, model.OccupancyFree, 1)
	if err := db.SetOccupancyProvider(ctx, model.OccupancyProvider{
		ID: "camera", Type: "vision", Priority: 10, StaleAfter: time.Minute, FreshnessRequired: true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetOccupancySensorMapping(ctx, model.OccupancySensorMapping{
		ProviderID: "camera", SensorID: "zone-a", BlockID: "block-a",
	}); err != nil {
		t.Fatal(err)
	}
	if err := railway.OccupancyService().Observe(ctx, model.OccupancyObservation{
		ProviderID: "camera", SensorID: "zone-a", State: model.OccupancyOccupied,
		Sequence: 1, ObservedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := routes.Reserve(ctx, model.User{Role: model.RoleDispatcher}, model.Session{ID: "session-1"}, "route-a-b"); !errors.Is(err, ErrRouteOccupied) {
		t.Fatalf("reserve error=%v", err)
	}
}

func TestRouteActivateRejectsLateConflict(t *testing.T) {
	for _, state := range []string{"reserved", "active"} {
		t.Run(state, func(t *testing.T) {
			ctx := context.Background()
			routes, railway, db, sim, bus := newRouteFixture(t)
			setRouteOccupancy(t, railway, model.OccupancyFree, 1)
			setRouteTurnoutRequirement(t, db, "diverging")
			dispatcher := model.User{Role: model.RoleDispatcher}
			sess := model.Session{ID: "session-1"}
			if err := routes.Reserve(ctx, dispatcher, sess, "route-a-b"); err != nil {
				t.Fatal(err)
			}
			if err := addLateRouteConflict(ctx, db, state); err != nil {
				t.Fatal(err)
			}
			events, unsubscribe := bus.Subscribe(8)
			defer unsubscribe()
			beforeAccessories := sim.Snapshot().Accessories

			err := routes.Activate(ctx, dispatcher, sess, "route-a-b")
			if !errors.Is(err, ErrRouteConflict) {
				t.Fatalf("activation error=%v", err)
			}
			assertRouteState(t, db, "reserved", sess.ID)
			assertNoAccessoryCommand(t, beforeAccessories, sim.Snapshot().Accessories)
			assertNoRouteActivated(t, events)
		})
	}
}

func TestRouteActivateRejectsInvalidReservationBeforeTurnoutCommand(t *testing.T) {
	for _, test := range []struct {
		name      string
		prepare   func(context.Context, *RouteService, model.User, model.Session) error
		activate  model.Session
		wantState string
		wantOwner string
	}{
		{
			name: "another session",
			prepare: func(ctx context.Context, routes *RouteService, user model.User, owner model.Session) error {
				return routes.Reserve(ctx, user, owner, "route-a-b")
			},
			activate:  model.Session{ID: "session-2"},
			wantState: "reserved",
			wantOwner: "session-1",
		},
		{
			name: "released route",
			prepare: func(ctx context.Context, routes *RouteService, user model.User, owner model.Session) error {
				if err := routes.Reserve(ctx, user, owner, "route-a-b"); err != nil {
					return err
				}
				return routes.Release(ctx, owner, "route-a-b")
			},
			activate:  model.Session{ID: "session-1"},
			wantState: "idle",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.Background()
			routes, railway, db, sim, bus := newRouteFixture(t)
			setRouteOccupancy(t, railway, model.OccupancyFree, 1)
			setRouteTurnoutRequirement(t, db, "diverging")
			dispatcher := model.User{Role: model.RoleDispatcher}
			owner := model.Session{ID: "session-1"}
			if err := test.prepare(ctx, routes, dispatcher, owner); err != nil {
				t.Fatal(err)
			}
			events, unsubscribe := bus.Subscribe(8)
			defer unsubscribe()
			beforeAccessories := sim.Snapshot().Accessories

			err := routes.Activate(ctx, dispatcher, test.activate, "route-a-b")
			if !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("activation error=%v", err)
			}
			assertRouteState(t, db, test.wantState, test.wantOwner)
			assertNoAccessoryCommand(t, beforeAccessories, sim.Snapshot().Accessories)
			assertNoRouteActivated(t, events)
		})
	}
}

func TestRouteActivateRevalidationRace(t *testing.T) {
	for _, test := range []struct {
		name    string
		mutate  func(context.Context, *store.Store, *RailwayService) error
		wantErr error
	}{
		{
			name: "late occupancy",
			mutate: func(ctx context.Context, db *store.Store, railway *RailwayService) error {
				return railway.OccupancyService().Observe(ctx, model.OccupancyObservation{
					ProviderID: "simulator", SensorID: "1", State: model.OccupancyOccupied,
					Sequence: 2, ObservedAt: time.Now().UTC(),
				})
			},
			wantErr: ErrRouteOccupied,
		},
		{
			name: "late conflict",
			mutate: func(ctx context.Context, db *store.Store, railway *RailwayService) error {
				return addLateRouteConflict(ctx, db, "reserved")
			},
			wantErr: ErrRouteConflict,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.Background()
			routes, railway, db, sim, bus := newRouteFixture(t)
			setRouteOccupancy(t, railway, model.OccupancyFree, 1)
			setRouteTurnoutRequirement(t, db, "diverging")
			dispatcher := model.User{Role: model.RoleDispatcher}
			sess := model.Session{ID: "session-1"}
			reserved := make(chan struct{})
			reserveErr := make(chan error, 1)
			invalidated := make(chan error, 1)
			activationErr := make(chan error, 1)
			events, unsubscribe := bus.Subscribe(8)
			defer unsubscribe()
			beforeAccessories := sim.Snapshot().Accessories

			go func() {
				err := routes.Reserve(ctx, dispatcher, sess, "route-a-b")
				reserveErr <- err
				close(reserved)
				if mutationErr := <-invalidated; err == nil && mutationErr != nil {
					err = mutationErr
				}
				if err == nil {
					err = routes.Activate(ctx, dispatcher, sess, "route-a-b")
				}
				activationErr <- err
			}()
			go func() {
				<-reserved
				invalidated <- test.mutate(ctx, db, railway)
			}()

			if err := <-reserveErr; err != nil {
				t.Fatalf("reserve error=%v", err)
			}
			if err := <-activationErr; !errors.Is(err, test.wantErr) {
				t.Fatalf("activation error=%v want %v", err, test.wantErr)
			}
			assertRouteState(t, db, "reserved", sess.ID)
			assertNoAccessoryCommand(t, beforeAccessories, sim.Snapshot().Accessories)
			assertNoRouteActivated(t, events)
		})
	}
}

func TestRouteActivationAndRelease(t *testing.T) {
	ctx := context.Background()
	routes, railway, db, sim, bus := newRouteFixture(t)
	setRouteOccupancy(t, railway, model.OccupancyFree, 1)
	setRouteTurnoutRequirement(t, db, "diverging")
	viewer := model.User{Role: model.RoleViewer}
	dispatcher := model.User{Role: model.RoleDispatcher}
	sess := model.Session{ID: "session-1"}
	other := model.Session{ID: "session-2"}

	if err := routes.Activate(ctx, viewer, sess, "route-a-b"); err == nil {
		t.Fatal("viewer activated route")
	}
	if err := routes.Activate(ctx, dispatcher, sess, "route-a-b"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unreserved route error=%v", err)
	}
	if err := routes.Reserve(ctx, dispatcher, sess, "route-a-b"); err != nil {
		t.Fatal(err)
	}
	if err := sim.Close(); err != nil {
		t.Fatal(err)
	}
	if err := routes.Activate(ctx, dispatcher, sess, "route-a-b"); err == nil {
		t.Fatal("activation succeeded while station disconnected")
	}
	stored, err := db.GetRoute(ctx, "route-a-b")
	if err != nil || stored.State != "reserved" {
		t.Fatalf("route after failed activation=%+v err=%v", stored, err)
	}
	if err := sim.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	ch, unsubscribe := bus.Subscribe(4)
	defer unsubscribe()
	if err := routes.Activate(ctx, dispatcher, sess, "route-a-b"); err != nil {
		t.Fatal(err)
	}
	activationDeadline := time.NewTimer(time.Second)
	defer activationDeadline.Stop()
	for {
		select {
		case event := <-ch:
			if event.Type == "route.activated" {
				goto activated
			}
		case <-activationDeadline.C:
			t.Fatal("route.activated event not published")
		}
	}

activated:
	setBlockAOccupancy(t, railway, model.OccupancyOccupied, 2)
	if event := <-ch; event.Type != "block.occupancy.changed" {
		t.Fatalf("expected train entering active route, got %v", event.Type)
	}
	stored, err = db.GetRoute(ctx, "route-a-b")
	if err != nil || stored.State != "active" {
		t.Fatalf("active route=%+v err=%v", stored, err)
	}
	if err := routes.Release(ctx, other, "route-a-b"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other session release error=%v", err)
	}
	if err := routes.Release(ctx, sess, "route-a-b"); err != nil {
		t.Fatal(err)
	}
	if event := <-ch; event.Type != "route.released" {
		t.Fatalf("event=%+v", event)
	}
	stored, err = db.GetRoute(ctx, "route-a-b")
	if err != nil || stored.State != "idle" || stored.ReservedBySession != "" {
		t.Fatalf("released route=%+v err=%v", stored, err)
	}
}

func addLateRouteConflict(ctx context.Context, db *store.Store, state string) error {
	if _, err := db.DB.ExecContext(ctx, `INSERT INTO routes(id,name,state,reserved_by_session) VALUES('route-conflict','Conflict',?,'other')`, state); err != nil {
		return err
	}
	_, err := db.DB.ExecContext(ctx, `INSERT INTO route_conflicts(route_id,conflict_route_id) VALUES('route-a-b','route-conflict')`)
	return err
}

func setRouteTurnoutRequirement(t *testing.T, db *store.Store, state string) {
	t.Helper()
	result, err := db.DB.ExecContext(context.Background(), `UPDATE route_turnouts SET required_state=? WHERE route_id='route-a-b'`, state)
	if err != nil {
		t.Fatal(err)
	}
	affected, err := result.RowsAffected()
	if err != nil || affected != 1 {
		t.Fatalf("route turnout requirement rows=%d err=%v", affected, err)
	}
}

func assertRouteState(t *testing.T, db *store.Store, state, owner string) {
	t.Helper()
	route, err := db.GetRoute(context.Background(), "route-a-b")
	if err != nil || route.State != state || route.ReservedBySession != owner {
		t.Fatalf("route=%+v err=%v want state=%q owner=%q", route, err, state, owner)
	}
}

func assertNoAccessoryCommand(t *testing.T, before, after map[int]simulator.AccessoryState) {
	t.Helper()
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("accessories changed: before=%+v after=%+v", before, after)
	}
}

func assertNoRouteActivated(t *testing.T, ch <-chan events.Event) {
	t.Helper()
	for {
		select {
		case event := <-ch:
			if event.Type == "route.activated" {
				t.Fatalf("unexpected route.activated event: %+v", event)
			}
		default:
			return
		}
	}
}
