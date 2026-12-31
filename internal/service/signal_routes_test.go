package service

import (
	"context"
	"testing"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/store"
)

func TestAutomaticSignalUsesEstablishedRouteAndStopsOnRelease(t *testing.T) {
	s, o, sim, _ := automaticSignalFixture(t, false)
	ctx := context.Background()
	l, err := s.store.ExportLayout(ctx)
	if err != nil {
		t.Fatal(err)
	}
	l.Routes = []model.RouteDefinition{{ID: "r1", Name: "Main", EntryNodeID: "n0", ExitNodeID: "n2", BlockIDs: []string{"a", "b"}, ConflictRouteIDs: []string{"r2"}}, {ID: "r2", Name: "Terminal", EntryNodeID: "n0", ExitNodeID: "n1", BlockIDs: []string{"a"}, ConflictRouteIDs: []string{"r1"}}}
	l.Signals[0].Routes = []model.SignalRouteBinding{{RouteID: "r1", Downstream: l.Signals[0].Downstream}, {RouteID: "r2", Downstream: model.SignalDownstream{Kind: model.SignalDownstreamTerminal, Aspect: "S"}}}
	l.Signals[0].Downstream = model.SignalDownstream{}
	if err := s.ApplyLayout(ctx, func() error {
		return s.coordinator.MutateLayout(false, func() error { return sqliteFixtureRepository(s.store).ImportLayout(ctx, l, true) })
	}); err != nil {
		t.Fatal(err)
	}
	observeAutomaticBlocks(t, o, 1, model.OccupancyFree, model.OccupancyFree, model.OccupancyFree)
	awaitAutomaticSignals(t, s, map[string]model.SignalAspectID{"a": "S", "b": "VL", "c": "A"})
	if err := s.coordinator.MutateRouting(func() error { return sqliteFixtureRepository(s.store).ReserveRoute(ctx, "r1", "session") }); err != nil {
		t.Fatal(err)
	}
	if err := s.coordinator.MutateRouting(func() error { return sqliteFixtureRepository(s.store).ActivateRoute(ctx, "r1", "session") }); err != nil {
		t.Fatal(err)
	}
	s.notify()
	awaitAutomaticSignals(t, s, map[string]model.SignalAspectID{"a": "VL", "b": "VL", "c": "A"})
	start := len(sim.ExtendedAccessoryCommands())
	if err := s.coordinator.MutateRouting(func() error { return sqliteFixtureRepository(s.store).ReleaseRoute(ctx, "r1", "session") }); err != nil {
		t.Fatal(err)
	}
	s.notify()
	awaitAutomaticSignals(t, s, map[string]model.SignalAspectID{"a": "S", "b": "VL", "c": "A"})
	for _, r := range sim.ExtendedAccessoryCommands()[start:] {
		if r.Command.Address == 1 && r.Command.Aspect != 0 {
			t.Fatal("opening after release", r)
		}
	}
	if err := s.coordinator.MutateRouting(func() error { return sqliteFixtureRepository(s.store).ReserveRoute(ctx, "r2", "session") }); err != nil {
		t.Fatal(err)
	}
	if err := s.coordinator.MutateRouting(func() error { return sqliteFixtureRepository(s.store).ActivateRoute(ctx, "r2", "session") }); err != nil {
		t.Fatal(err)
	}
	s.notify()
	awaitAutomaticSignals(t, s, map[string]model.SignalAspectID{"a": "A", "b": "VL", "c": "A"})
}

func routedBALInput() BALSignalInput {
	a := balInput("a")
	a.Definition.Routes = []model.SignalRouteBinding{{RouteID: "r1", Downstream: model.SignalDownstream{Kind: model.SignalDownstreamSignal, SignalID: "b"}}, {RouteID: "r2", Downstream: model.SignalDownstream{Kind: model.SignalDownstreamSignal, SignalID: "c"}}}
	a.Definition.Downstream = model.SignalDownstream{}
	return a
}

func TestBALRouteSelectionAndUnknownPolicy(t *testing.T) {
	a, b, c := routedBALInput(), balInput("b"), balInput("c")
	c.Occupancy = model.OccupancyOccupied
	for _, tc := range []struct {
		route, reason string
		want          model.SignalAspectID
	}{{"r1", "", "VL"}, {"r2", "", "A"}, {"r1", "route_conflict", "S"}, {"r1", "route_turnout_unconfirmed", "S"}, {"missing", "", "S"}, {"", "route_not_established", "S"}} {
		a.Route = &SignalRouteSelection{RouteID: tc.route, Reason: tc.reason}
		for _, binding := range a.Definition.Routes {
			if binding.RouteID == tc.route {
				a.Route.Downstream = binding.Downstream
			}
		}
		got := CalculateBAL(map[string]BALSignalInput{"a": a, "b": b, "c": c})["a"]
		if got.Aspect != tc.want {
			t.Fatalf("%+v: %+v", tc, got)
		}
	}
	a.Route = &SignalRouteSelection{RouteID: "r1", Downstream: a.Definition.Routes[0].Downstream}
	b.Occupancy = model.OccupancyUnknown
	if got := CalculateBAL(map[string]BALSignalInput{"a": a, "b": b, "c": c})["a"]; got.Aspect != "A" {
		t.Fatal("next UNKNOWN must retain WARNING", got)
	}
	a.Occupancy = model.OccupancyUnknown
	if got := CalculateBAL(map[string]BALSignalInput{"a": a, "b": b, "c": c})["a"]; got.Aspect != "S" {
		t.Fatal("protected UNKNOWN must stop", got)
	}
}

func TestSignalRouteAuthorizationMatrix(t *testing.T) {
	d := routedBALInput().Definition
	for _, kind := range []string{"ready", "idle", "reserved", "ambiguous", "conflict", "shared_block", "shared_turnout", "pending", "wrong_position", "unknown", "failed"} {
		t.Run(kind, func(t *testing.T) {
			snapshot := store.SignalRoutingSnapshot{Definitions: map[string]model.RouteDefinition{"r1": {ID: "r1", BlockIDs: []string{"a"}, TurnoutStates: map[string]string{"t": "straight"}}, "r2": {ID: "r2"}}, Routes: map[string]model.Route{"r1": {ID: "r1", State: "active"}}, Turnouts: map[string]model.Turnout{"t": {ID: "t", DesiredPosition: "straight", ReportedPosition: "straight", ReportedStatus: station.AccessoryReportKnown, Quality: station.AccessoryReportStation, CommandStatus: model.TurnoutCommandSucceeded}}}
			switch kind {
			case "idle", "reserved":
				r := snapshot.Routes["r1"]
				r.State = kind
				snapshot.Routes["r1"] = r
			case "ambiguous":
				snapshot.Routes["r2"] = model.Route{ID: "r2", State: "active"}
			case "conflict", "shared_block", "shared_turnout":
				snapshot.Routes["other"] = model.Route{ID: "other", State: "reserved"}
				other := model.RouteDefinition{ID: "other"}
				if kind == "conflict" {
					other.ConflictRouteIDs = []string{"r1"}
				}
				if kind == "shared_block" {
					other.BlockIDs = []string{"a"}
				}
				if kind == "shared_turnout" {
					other.TurnoutStates = map[string]string{"t": "straight"}
				}
				snapshot.Definitions["other"] = other
			case "pending", "wrong_position", "unknown", "failed":
				v := snapshot.Turnouts["t"]
				if kind == "pending" {
					v.Pending = true
				}
				if kind == "wrong_position" {
					v.ReportedPosition = "diverging"
				}
				if kind == "unknown" {
					v.ReportedStatus = station.AccessoryReportUnknown
				}
				if kind == "failed" {
					v.CommandStatus = model.TurnoutCommandFailed
				}
				snapshot.Turnouts["t"] = v
			}
			got := SelectSignalRoute(d, snapshot)
			if (got.Reason == "") != (kind == "ready") {
				t.Fatalf("%s: %+v", kind, got)
			}
		})
	}
}

func TestFixedSignalConflictSelectionIsStable(t *testing.T) {
	s := NewSignalService(nil, nil, nil, nil)
	r := &signalRuntime{definition: model.SignalDefinition{ProtectedBlockID: "a"}}
	s.routing = store.SignalRoutingSnapshot{Definitions: map[string]model.RouteDefinition{"z": {ID: "z", BlockIDs: []string{"a"}}, "a": {ID: "a", BlockIDs: []string{"a"}}}, Routes: map[string]model.Route{"z": {ID: "z", State: "reserved"}, "a": {ID: "a", State: "reserved"}}}
	for range 100 {
		selection := s.routeSelectionLocked(r)
		if selection.RouteID != "a" || selection.Reason != "route_protected" {
			t.Fatal("map order changed conflict generation", selection)
		}
	}
}
