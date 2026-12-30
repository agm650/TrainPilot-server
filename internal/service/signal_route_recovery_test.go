package service

import (
	"context"
	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/model/topologyfixture"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/station/simulator"
	"github.com/agm650/TrainPilot-server/internal/store"
	"path/filepath"
	"testing"
	"time"
)

func TestSignalRecoveryRequiresFreshTurnoutQueryAfterReconnect(t *testing.T) {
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
	l.Blocks = []model.BlockDefinition{{ID: "block", Name: "Block", TrackSectionIDs: []string{"approach"}, TurnoutIDs: []string{tid}}, {ID: "next", Name: "Next", TrackSectionIDs: []string{"exit"}}}
	p := model.SNCFBAL3Profile()
	l.SignalProfiles = []model.SignalProfile{p}
	l.Routes = []model.RouteDefinition{{ID: "main", Name: "Main", EntryNodeID: "entry", ExitNodeID: "exit", BlockIDs: []string{"block", "next"}, TurnoutStates: map[string]string{tid: "straight"}}}
	l.Signals = []model.SignalDefinition{{ID: "s1", Name: "Signal", ProfileID: p.ID, Mode: model.SignalModeAutomatic, ProtectedBlockID: "block", Placement: model.SignalPlacement{TrackSectionID: "approach", EntryNodeID: "entry"}, Routes: []model.SignalRouteBinding{{RouteID: "main", Downstream: model.SignalDownstream{Kind: model.SignalDownstreamTerminal, Aspect: "S"}}}, Endpoint: model.SignalEndpoint{Kind: model.SignalEndpointDCCExtended, LinearAddress: 1, AspectCodes: map[model.SignalAspectID]int{"S": 0, "A": 7, "VL": 16}}}}
	if err := db.ImportLayout(ctx, l, true); err != nil {
		t.Fatal(err)
	}
	if err := db.SetTurnoutState(ctx, tid, "straight"); err != nil {
		t.Fatal(err)
	} // Persisted position alone must not authorize.
	if err := db.ReserveRoute(ctx, "main", "owner"); err != nil {
		t.Fatal(err)
	}
	if err := db.ActivateRoute(ctx, "main", "owner"); err != nil {
		t.Fatal(err)
	}
	sim := simulator.New()
	defer sim.Close()
	_ = sim.Connect(ctx)
	_ = sim.SetTrackPower(ctx, true)
	bus := events.New()
	o := signalOccupancyFixture(t, db, bus)
	signalObserveBlock(t, o, model.OccupancyFree, 1)
	s := NewSignalService(db, sim, bus, o)
	_ = s.SetOpeningDelay(0)
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	awaitSignal(t, s, func(v model.SignalState) bool {
		return !v.Pending && v.CommandedAspect != nil && *v.CommandedAspect == "S" && v.InhibitedReason == "route_turnout_resynchronizing"
	})
	for _, r := range sim.ExtendedAccessoryCommands() {
		if r.Command.Aspect != 0 {
			t.Fatal("persisted turnout reopened signal")
		}
	}
	address := l.Turnouts[0].Endpoints[0].LinearAddress
	if err := sim.SetBasicAccessory(ctx, station.AccessoryCommand{Address: address, Position: station.AccessoryPosition1}); err != nil {
		t.Fatal(err)
	}
	awaitSignal(t, s, func(v model.SignalState) bool { return v.CommandedAspect != nil && *v.CommandedAspect == "A" })
	s.ObserveStatus(station.Status{Connectivity: station.Degraded, TrackPower: "unknown"})
	state, _ := s.State("s1")
	if state.CommandedAspect != nil || state.ReportedAspect != nil || state.Synchronized {
		t.Fatal("lost connection retained confirmation", state)
	}
	if err := sim.SetBasicAccessory(ctx, station.AccessoryCommand{Address: address, Position: station.AccessoryPosition2}); err != nil {
		t.Fatal(err)
	}
	start := len(sim.ExtendedAccessoryCommands())
	s.ObserveStatus(station.Status{Connectivity: station.Online, TrackPower: "on"})
	awaitSignal(t, s, func(v model.SignalState) bool {
		return v.CommandedAspect != nil && *v.CommandedAspect == "S" && !v.Pending
	})
	deadline := time.Now().Add(time.Second)
	observedChangedPosition := false
	for time.Now().Before(deadline) {
		s.mu.RLock()
		fresh := s.freshTurnouts[tid]
		s.mu.RUnlock()
		if fresh == "diverging" {
			observedChangedPosition = true
			break
		}
		time.Sleep(time.Millisecond)
	}
	if !observedChangedPosition {
		t.Fatal("fresh query did not observe the changed turnout position")
	}
	for _, r := range sim.ExtendedAccessoryCommands()[start:] {
		if r.Command.Aspect != 0 {
			t.Fatal("old route alignment replayed after reconnect", r)
		}
	}
	if err := sim.SetBasicAccessory(ctx, station.AccessoryCommand{Address: address, Position: station.AccessoryPosition1}); err != nil {
		t.Fatal(err)
	}
	awaitSignal(t, s, func(v model.SignalState) bool {
		return v.CommandedAspect != nil && *v.CommandedAspect == "A" && !v.Pending
	})
}

func TestSignalResynchronizationOpeningPacing(t *testing.T) {
	s, o, sim, _ := automaticSignalFixture(t, false)
	observeAutomaticBlocks(t, o, 1, model.OccupancyFree, model.OccupancyFree, model.OccupancyFree)
	awaitAutomaticSignals(t, s, map[string]model.SignalAspectID{"a": "VL", "b": "VL", "c": "A"})
	seen := map[int]bool{}
	var previous time.Time
	for _, r := range sim.ExtendedAccessoryCommands() {
		if r.Command.Aspect == 0 || seen[r.Command.Address] {
			continue
		}
		seen[r.Command.Address] = true
		if !previous.IsZero() && r.At.Sub(previous) < DefaultSignalResyncInterval {
			t.Fatal("recovery openings exceeded configured rate", r.At.Sub(previous))
		}
		previous = r.At
	}
	if len(seen) != 3 {
		t.Fatal("missing paced openings", seen)
	}
	if s.SetResyncInterval(time.Second) == nil {
		t.Fatal("running pacing configuration changed")
	}
}
