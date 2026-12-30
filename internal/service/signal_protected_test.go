package service

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/model/topologyfixture"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/station/simulator"
	"github.com/agm650/TrainPilot-server/internal/store"
)

func protectedBALInput(id string) BALSignalInput {
	p := model.SNCFBAL4Profile()
	down := model.SignalDownstream{Kind: model.SignalDownstreamTerminal, Aspect: "C"}
	input := BALSignalInput{Definition: model.SignalDefinition{ID: id, Name: id, ProfileID: p.ID, Mode: model.SignalModeAutomatic, ProtectedBlockID: id, Placement: model.SignalPlacement{TrackSectionID: id, EntryNodeID: id}, Routes: []model.SignalRouteBinding{{RouteID: id, Downstream: down}}, Endpoint: model.SignalEndpoint{Kind: model.SignalEndpointDCCExtended, LinearAddress: 1, AspectCodes: map[model.SignalAspectID]int{"C": 0, "S": 1, "A": 7, "VL": 16}}}, Profile: p, Occupancy: model.OccupancyFree, Available: true, ProtectionBlocksFree: true, Route: &SignalRouteSelection{RouteID: id, Downstream: down}}
	a := model.SignalAspectID("A")
	input.State = model.SignalState{ID: id, DesiredAspect: a, CommandedAspect: &a, Synchronized: true}
	return input
}

func TestProtectedBALPathStopsAndWarningPropagation(t *testing.T) {
	for _, kind := range []string{"clear", "occupied", "unknown", "next-occupied", "next-unknown", "next-conflict", "conflict", "turnout-unknown", "zone-occupied", "zone-unknown", "offline"} {
		a, b := protectedBALInput("a"), protectedBALInput("b")
		a.Definition.Routes[0].Downstream = model.SignalDownstream{Kind: model.SignalDownstreamSignal, SignalID: "b"}
		a.Route.Downstream = a.Definition.Routes[0].Downstream
		wantA, wantB := model.SignalAspectID("VL"), model.SignalAspectID("A")
		switch kind {
		case "occupied":
			a.Occupancy = model.OccupancyOccupied
			wantA = "S"
		case "unknown":
			a.Occupancy = model.OccupancyUnknown
			wantA = "C"
		case "next-occupied":
			b.Occupancy = model.OccupancyOccupied
			wantA, wantB = "A", "S"
		case "next-unknown":
			b.Occupancy = model.OccupancyUnknown
			wantA, wantB = "A", "C"
		case "next-conflict":
			b.Route.Reason = "route_conflict"
			wantA, wantB = "A", "C"
		case "conflict":
			a.Route.Reason = "route_conflict"
			wantA = "C"
		case "turnout-unknown":
			a.Route.Reason = "route_turnout_unconfirmed"
			wantA = "C"
		case "zone-occupied", "zone-unknown":
			a.ProtectionBlocksFree = false
			wantA = "C"
		case "offline":
			a.Available = false
			wantA = "C"
		}
		got := CalculateBAL(map[string]BALSignalInput{"a": a, "b": b})
		if got["a"].Aspect != wantA || got["b"].Aspect != wantB {
			t.Fatalf("%s: %+v", kind, got)
		}
	}
}

func TestProtectedRouteRejectsUnmappedFlankProtection(t *testing.T) {
	// Declared flank turnouts are protected even if they are not traversed.
	s := &SignalService{turnoutBlocks: map[string]bool{"zone": true}, turnoutBlockIDs: map[string]string{"main": "zone"},
		routing: store.SignalRoutingSnapshot{Definitions: map[string]model.RouteDefinition{"route": {ID: "route", BlockIDs: []string{"block", "zone"}, TurnoutStates: map[string]string{"main": "straight", "flank": "straight"}}}}}
	r := &signalRuntime{definition: model.SignalDefinition{ProtectedBlockID: "block"}}
	selection := &SignalRouteSelection{RouteID: "route"}
	snapshot := OccupancySnapshot{Blocks: map[string]model.BlockOccupancy{"block": {State: model.OccupancyFree}, "zone": {State: model.OccupancyFree}}}
	for _, owner := range []string{"", "outside", "zone"} {
		s.turnoutBlockIDs["flank"] = owner
		want := owner == "zone"
		if s.routeProtectionFreeLocked(r, selection, snapshot) != want || s.routeBlocksFreeLocked(selection, snapshot) != want {
			t.Fatal("unmapped or undeclared flank zone admitted", owner)
		}
	}
}

func protectedSignalFixture(t *testing.T, two bool) (*SignalService, *OccupancyService, *simulator.Simulator, *store.Store) {
	t.Helper()
	ctx := context.Background()
	db, sim, bus := signalServiceFixture(t)
	l, err := db.ExportLayout(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p := model.SNCFBAL4Profile()
	l.SignalProfiles = []model.SignalProfile{p}
	d := &l.Signals[0]
	d.ProfileID, d.Mode, d.FallbackAspect = p.ID, model.SignalModeAutomatic, "C"
	d.Routes = []model.SignalRouteBinding{{RouteID: "forward", Downstream: model.SignalDownstream{Kind: model.SignalDownstreamTerminal, Aspect: "C"}}}
	d.Downstream = model.SignalDownstream{}
	d.Endpoint.AspectCodes = map[model.SignalAspectID]int{"C": 0, "S": 1, "A": 7, "VL": 16}
	l.Routes = []model.RouteDefinition{{ID: "forward", Name: "Forward", EntryNodeID: "a", ExitNodeID: "b", BlockIDs: []string{"block"}}}
	if two {
		reverse := *d
		reverse.ID, reverse.Placement.EntryNodeID, reverse.Endpoint.LinearAddress = "s2", "b", 2
		reverse.Routes = []model.SignalRouteBinding{{RouteID: "reverse", Downstream: model.SignalDownstream{Kind: model.SignalDownstreamTerminal, Aspect: "C"}}}
		l.Signals = append(l.Signals, reverse)
		l.Routes = append(l.Routes, model.RouteDefinition{ID: "reverse", Name: "Reverse", EntryNodeID: "b", ExitNodeID: "a", BlockIDs: []string{"block"}})
	}
	if err := db.ImportLayout(ctx, l, true); err != nil {
		t.Fatal(err)
	}
	o := signalOccupancyFixture(t, db, bus)
	_ = sim.SetTrackPower(ctx, true)
	s := NewSignalService(db, sim, bus, o)
	_ = s.SetOpeningDelay(0)
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s, o, sim, db
}

func TestProtectedBALConcurrentRoutesOccupationAndCancellation(t *testing.T) {
	s, o, _, db := protectedSignalFixture(t, true)
	ctx := context.Background()
	signalObserveBlock(t, o, model.OccupancyFree, 1)
	awaitAutomaticSignals(t, s, map[string]model.SignalAspectID{"s1": "C", "s2": "C"})
	start := make(chan struct{})
	type result struct {
		id  string
		err error
	}
	results := make(chan result, 2)
	for _, id := range []string{"forward", "reverse"} {
		go func(id string) { <-start; results <- result{id, db.ReserveRoute(ctx, id, "owner")} }(id)
	}
	close(start)
	winner, successes := "", 0
	for range 2 {
		r := <-results
		if r.err == nil {
			winner = r.id
			successes++
		}
	}
	if successes != 1 {
		t.Fatal("concurrent incompatible routes admitted", successes)
	}
	if err := db.ActivateRoute(ctx, winner, "owner"); err != nil {
		t.Fatal(err)
	}
	s.notify()
	winnerSignal, loserSignal := "s1", "s2"
	if winner == "reverse" {
		winnerSignal, loserSignal = loserSignal, winnerSignal
	}
	awaitAutomaticSignals(t, s, map[string]model.SignalAspectID{winnerSignal: "A", loserSignal: "C"})
	signalObserveBlock(t, o, model.OccupancyOccupied, 2)
	awaitAutomaticSignals(t, s, map[string]model.SignalAspectID{winnerSignal: "S", loserSignal: "C"})
	signalObserveBlock(t, o, model.OccupancyUnknown, 3)
	awaitAutomaticSignals(t, s, map[string]model.SignalAspectID{"s1": "C", "s2": "C"})
	signalObserveBlock(t, o, model.OccupancyFree, 4)
	awaitAutomaticSignals(t, s, map[string]model.SignalAspectID{winnerSignal: "A", loserSignal: "C"})
	if err := db.ReleaseRoute(ctx, winner, "owner"); err != nil {
		t.Fatal(err)
	}
	s.notify()
	awaitAutomaticSignals(t, s, map[string]model.SignalAspectID{"s1": "C", "s2": "C"})
	for _, state := range s.Snapshot() {
		if state.ReportQuality != nil && *state.ReportQuality == station.AccessoryReportPhysical {
			t.Fatal("invented physical confirmation", state)
		}
	}
}

func TestProtectedManualSemaphoreStillChecksFinalRoute(t *testing.T) {
	s, o, sim, db := protectedSignalFixture(t, false)
	ctx := context.Background()
	signalObserveBlock(t, o, model.OccupancyOccupied, 1)
	awaitSignal(t, s, func(v model.SignalState) bool {
		return !v.Pending && v.CommandedAspect != nil && *v.CommandedAspect == "C"
	})
	if err := s.SetMode(ctx, signalDispatcher, "s1", model.SignalModeManual); err != nil {
		t.Fatal(err)
	}
	awaitSignal(t, s, func(v model.SignalState) bool {
		return !v.Pending && v.CommandedAspect != nil && *v.CommandedAspect == "C"
	})
	if err := s.CommandAspect(ctx, signalDispatcher, "s1", "S"); !errors.Is(err, ErrSignalUnsafe) {
		t.Fatal("S bypassed an unestablished path", err)
	}
	if err := db.ReserveRoute(ctx, "forward", "owner"); err != nil {
		t.Fatal(err)
	}
	if err := db.ActivateRoute(ctx, "forward", "owner"); err != nil {
		t.Fatal(err)
	}
	s.notify()
	awaitSignal(t, s, func(v model.SignalState) bool {
		return !v.Pending && v.CommandedAspect != nil && *v.CommandedAspect == "C" && v.ComputedAspect == "S" && v.Synchronized
	})
	if err := s.CommandAspect(ctx, signalDispatcher, "s1", "S"); err != nil {
		t.Fatal(err)
	}
	if err := s.CommandAspect(ctx, signalDispatcher, "s1", "C"); err != nil {
		t.Fatal(err)
	}
	release, err := s.gate.acquire(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if release != nil {
			release()
		}
	}()
	start := len(sim.ExtendedAccessoryCommands())
	result := make(chan error, 1)
	go func() { result <- s.CommandAspect(ctx, signalDispatcher, "s1", "S") }()
	awaitSignal(t, s, func(v model.SignalState) bool { return v.Pending && v.DesiredAspect == "S" })
	if err := db.ReleaseRoute(ctx, "forward", "owner"); err != nil {
		t.Fatal(err)
	}
	release()
	release = nil
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("S sent after route cancellation")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("pending S did not finish")
	}
	awaitSignal(t, s, func(v model.SignalState) bool {
		return !v.Pending && v.CommandedAspect != nil && *v.CommandedAspect == "C"
	})
	for _, record := range sim.ExtendedAccessoryCommands()[start:] {
		if record.Command.Aspect != 0 {
			t.Fatal("non-protective stop sent on cancelled path", record)
		}
	}
}

func TestProtectedBALRequiresFreeTurnoutProtectionZone(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(filepath.Join(t.TempDir(), "fixture.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	l := topologyfixture.Simple()
	tid := l.Turnouts[0].ID
	l.TopologyNodes = append(l.TopologyNodes, model.TopologyNode{ID: "entry", Kind: model.TopologyNodeBoundary}, model.TopologyNode{ID: "exit", Kind: model.TopologyNodeBoundary})
	l.TrackSections = []model.TrackSection{{ID: "approach", Name: "Approach", NodeAID: "entry", NodeBID: tid + "-stem"}, {ID: "exit", Name: "Exit", NodeAID: tid + "-straight", NodeBID: "exit"}}
	l.Blocks = []model.BlockDefinition{{ID: "block", Name: "Block", TrackSectionIDs: []string{"approach"}}, {ID: "zone", Name: "Turnout zone", TurnoutIDs: []string{tid}}, {ID: "next", Name: "Next", TrackSectionIDs: []string{"exit"}}}
	p := model.SNCFBAL4Profile()
	l.SignalProfiles = []model.SignalProfile{p}
	l.Routes = []model.RouteDefinition{{ID: "main", Name: "Main", EntryNodeID: "entry", ExitNodeID: "exit", BlockIDs: []string{"block", "zone", "next"}, TurnoutStates: map[string]string{tid: "straight"}}}
	l.Signals = []model.SignalDefinition{{ID: "s1", Name: "Signal", ProfileID: p.ID, Mode: model.SignalModeAutomatic, ProtectedBlockID: "block", Placement: model.SignalPlacement{TrackSectionID: "approach", EntryNodeID: "entry"}, Routes: []model.SignalRouteBinding{{RouteID: "main", Downstream: model.SignalDownstream{Kind: model.SignalDownstreamTerminal, Aspect: "C"}}}, Endpoint: model.SignalEndpoint{Kind: model.SignalEndpointDCCExtended, LinearAddress: 1, AspectCodes: map[model.SignalAspectID]int{"C": 0, "S": 1, "A": 7, "VL": 16}}}}
	if err := db.ImportLayout(ctx, l, true); err != nil {
		t.Fatal(err)
	}
	if err := db.SetTurnoutState(ctx, tid, "straight"); err != nil {
		t.Fatal(err)
	}
	if err := db.ReserveRoute(ctx, "main", "owner"); err != nil {
		t.Fatal(err)
	}
	if err := db.ActivateRoute(ctx, "main", "owner"); err != nil {
		t.Fatal(err)
	}
	sim, bus := simulator.New(), events.New()
	defer sim.Close()
	_ = sim.Connect(ctx)
	_ = sim.SetTrackPower(ctx, true)
	if err := sim.SetBasicAccessory(ctx, station.AccessoryCommand{Address: l.Turnouts[0].Endpoints[0].LinearAddress, Position: station.AccessoryPosition1}); err != nil {
		t.Fatal(err)
	}
	o := signalOccupancyFixture(t, db, bus)
	if err := db.SetOccupancySensorMapping(ctx, model.OccupancySensorMapping{ProviderID: "external", SensorID: "zone", BlockID: "zone"}); err != nil {
		t.Fatal(err)
	}
	signalObserveBlock(t, o, model.OccupancyFree, 1)
	s := NewSignalService(db, sim, bus, o)
	_ = s.SetOpeningDelay(0)
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	awaitSignal(t, s, func(v model.SignalState) bool {
		return !v.Pending && v.CommandedAspect != nil && *v.CommandedAspect == "C" && v.InhibitedReason == "route_protection_not_free"
	})
	for i, state := range []model.OccupancyState{model.OccupancyFree, model.OccupancyOccupied, model.OccupancyUnknown, model.OccupancyFree} {
		if err := o.Observe(ctx, model.OccupancyObservation{ProviderID: "external", SensorID: "zone", State: state, Sequence: uint64(i + 1), ObservedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
		want := model.SignalAspectID("C")
		if state == model.OccupancyFree {
			want = "A"
		}
		awaitSignal(t, s, func(v model.SignalState) bool {
			return !v.Pending && v.CommandedAspect != nil && *v.CommandedAspect == want
		})
	}
	if err := db.SetTurnoutState(ctx, tid, "diverging"); err != nil {
		t.Fatal(err)
	}
	s.notify()
	awaitSignal(t, s, func(v model.SignalState) bool {
		return !v.Pending && v.CommandedAspect != nil && *v.CommandedAspect == "C"
	})
}
