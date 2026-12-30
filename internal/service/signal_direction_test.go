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

func TestDirectionEstablishedPathMatrix(t *testing.T) {
	p := model.SNCFTID3Profile()
	for _, direction := range []model.SignalAspectID{"D1", "D2", "D3"} {
		for _, kind := range []string{"ready", "unknown", "wrong", "pending", "conflict", "ambiguous", "idle", "stale", "offline"} {
			d := model.SignalDefinition{ID: "tid", Name: "TID", ProfileID: p.ID, Mode: model.SignalModeAutomatic, ProtectedBlockID: "block", Placement: model.SignalPlacement{TrackSectionID: "ab", EntryNodeID: "a"},
				Routes:   []model.SignalRouteBinding{{RouteID: "r1", Indication: direction, Downstream: model.SignalDownstream{Kind: model.SignalDownstreamTerminal, Aspect: "OFF"}}, {RouteID: "r2", Indication: "D3", Downstream: model.SignalDownstream{Kind: model.SignalDownstreamTerminal, Aspect: "OFF"}}},
				Endpoint: model.SignalEndpoint{Kind: model.SignalEndpointDCCExtended, LinearAddress: 1, AspectCodes: map[model.SignalAspectID]int{"OFF": 0, "D1": 7, "D2": 15, "D3": 27}}}
			snapshot := store.SignalRoutingSnapshot{Definitions: map[string]model.RouteDefinition{"r1": {ID: "r1", BlockIDs: []string{"block"}, TurnoutStates: map[string]string{"t": "straight"}}, "r2": {ID: "r2"}}, Routes: map[string]model.Route{"r1": {ID: "r1", State: "active"}}, Turnouts: map[string]model.Turnout{"t": {ID: "t", DesiredPosition: "straight", ReportedPosition: "straight", ReportedStatus: station.AccessoryReportKnown, Quality: station.AccessoryReportStation, CommandStatus: model.TurnoutCommandSucceeded}}}
			turnout := snapshot.Turnouts["t"]
			switch kind {
			case "unknown":
				turnout.ReportedStatus = station.AccessoryReportUnknown
			case "wrong":
				turnout.ReportedPosition = "diverging"
			case "pending":
				turnout.Pending = true
			case "conflict":
				snapshot.Definitions["other"] = model.RouteDefinition{ID: "other", BlockIDs: []string{"block"}}
				snapshot.Routes["other"] = model.Route{ID: "other", State: "reserved"}
			case "ambiguous":
				snapshot.Routes["r2"] = model.Route{ID: "r2", State: "active"}
			case "idle":
				snapshot.Routes["r1"] = model.Route{ID: "r1", State: "idle"}
			}
			snapshot.Turnouts["t"] = turnout
			route := SelectSignalRoute(d, snapshot)
			if kind == "stale" {
				route.Reason = "route_turnout_resynchronizing"
			}
			for _, occupancy := range []model.OccupancyState{model.OccupancyFree, model.OccupancyOccupied, model.OccupancyUnknown} {
				got := CalculateBAL(map[string]BALSignalInput{"tid": {Definition: d, Profile: p, Occupancy: occupancy, Available: kind != "offline", Route: &route}})["tid"]
				want := model.SignalAspectID("OFF")
				if kind == "ready" {
					want = direction
				}
				if got.Aspect != want {
					t.Fatalf("direction=%s kind=%s occupancy=%s got=%+v", direction, kind, occupancy, got)
				}
			}
		}
	}
}

func TestDirectionRequiresFreshTurnoutAfterReconnect(t *testing.T) {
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
	p := model.SNCFTID3Profile()
	l.SignalProfiles = []model.SignalProfile{p}
	l.Routes = []model.RouteDefinition{{ID: "main", Name: "Main", EntryNodeID: "entry", ExitNodeID: "exit", BlockIDs: []string{"block", "next"}, TurnoutStates: map[string]string{tid: "straight"}}}
	l.Signals = []model.SignalDefinition{{ID: "s1", Name: "TID", ProfileID: p.ID, Mode: model.SignalModeAutomatic, ProtectedBlockID: "block", Placement: model.SignalPlacement{TrackSectionID: "approach", EntryNodeID: "entry"}, Routes: []model.SignalRouteBinding{{RouteID: "main", Indication: "D2", Downstream: model.SignalDownstream{Kind: model.SignalDownstreamTerminal, Aspect: "OFF"}}}, Endpoint: model.SignalEndpoint{Kind: model.SignalEndpointDCCExtended, LinearAddress: 1, AspectCodes: map[model.SignalAspectID]int{"OFF": 0, "D1": 7, "D2": 15, "D3": 27}}}}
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
	// Reuse the real simulator and event bus; persisted output state alone is insufficient.
	sim, bus := simulator.New(), events.New()
	defer sim.Close()
	if err := sim.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	_ = sim.SetTrackPower(ctx, true)
	s := NewSignalService(db, sim, bus, nil)
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	awaitSignal(t, s, func(v model.SignalState) bool {
		return !v.Pending && v.CommandedAspect != nil && *v.CommandedAspect == "OFF" && v.InhibitedReason == "route_turnout_resynchronizing"
	})
	address := l.Turnouts[0].Endpoints[0].LinearAddress
	if err := sim.SetBasicAccessory(ctx, station.AccessoryCommand{Address: address, Position: station.AccessoryPosition1}); err != nil {
		t.Fatal(err)
	}
	awaitSignal(t, s, func(v model.SignalState) bool {
		return !v.Pending && v.CommandedAspect != nil && *v.CommandedAspect == "D2"
	})
	start := len(sim.ExtendedAccessoryCommands())
	s.ObserveStatus(station.Status{Connectivity: station.Degraded, TrackPower: "on"})
	if err := sim.SetBasicAccessory(ctx, station.AccessoryCommand{Address: address, Position: station.AccessoryPosition2}); err != nil {
		t.Fatal(err)
	}
	s.ObserveStatus(station.Status{Connectivity: station.Online, TrackPower: "on"})
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.RLock()
		fresh := s.freshTurnouts[tid]
		s.mu.RUnlock()
		if fresh == "diverging" {
			break
		}
		time.Sleep(time.Millisecond)
	}
	s.mu.RLock()
	fresh := s.freshTurnouts[tid]
	s.mu.RUnlock()
	if fresh != "diverging" {
		t.Fatal("turnout was not reread")
	}
	awaitSignal(t, s, func(v model.SignalState) bool {
		return !v.Pending && v.CommandedAspect != nil && *v.CommandedAspect == "OFF"
	})
	for _, record := range sim.ExtendedAccessoryCommands()[start:] {
		if record.Command.Aspect != 0 {
			t.Fatal("old direction replayed", record)
		}
	}
}

func TestDirectionRuntimeChangesAndManualContradictions(t *testing.T) {
	ctx := context.Background()
	db, sim, bus := signalServiceFixture(t)
	l, err := db.ExportLayout(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p := model.SNCFTID3Profile()
	l.SignalProfiles = []model.SignalProfile{p}
	d := &l.Signals[0]
	d.ProfileID, d.Mode, d.FallbackAspect = p.ID, model.SignalModeAutomatic, "OFF"
	d.Downstream = model.SignalDownstream{}
	d.Endpoint.AspectCodes = map[model.SignalAspectID]int{"OFF": 0, "D1": 7, "D2": 15, "D3": 27}
	for i, id := range []string{"r1", "r2"} {
		l.Routes = append(l.Routes, model.RouteDefinition{ID: id, Name: id, EntryNodeID: "a", ExitNodeID: "b", BlockIDs: []string{"block"}})
		d.Routes = append(d.Routes, model.SignalRouteBinding{RouteID: id, Indication: []model.SignalAspectID{"D1", "D3"}[i], Downstream: model.SignalDownstream{Kind: model.SignalDownstreamTerminal, Aspect: "OFF"}})
	}
	if err := db.ImportLayout(ctx, l, true); err != nil {
		t.Fatal(err)
	}
	_ = sim.SetTrackPower(ctx, true)
	s := NewSignalService(db, sim, bus, nil) // Direction does not imply free occupancy.
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	wait := func(aspect model.SignalAspectID) {
		t.Helper()
		awaitSignal(t, s, func(v model.SignalState) bool {
			return !v.Pending && v.CommandedAspect != nil && *v.CommandedAspect == aspect && v.DesiredAspect == aspect
		})
	}
	wait("OFF")
	activate := func(id string) {
		t.Helper()
		if err := db.ReserveRoute(ctx, id, "owner"); err != nil {
			t.Fatal(err)
		}
		if err := db.ActivateRoute(ctx, id, "owner"); err != nil {
			t.Fatal(err)
		}
		s.notify()
	}
	activate("r1")
	wait("D1")
	if err := db.ReleaseRoute(ctx, "r1", "owner"); err != nil {
		t.Fatal(err)
	}
	s.notify()
	wait("OFF")
	activate("r2")
	wait("D3")
	if err := s.SetMode(ctx, signalDispatcher, "s1", model.SignalModeManual); err != nil {
		t.Fatal(err)
	}
	wait("OFF")
	if err := s.CommandAspect(ctx, signalDispatcher, "s1", "D1"); !errors.Is(err, ErrSignalUnsafe) {
		t.Fatal("fabricated direction accepted", err)
	}
	if err := s.CommandAspect(ctx, signalDispatcher, "s1", "D3"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetMode(ctx, signalDispatcher, "s1", model.SignalModeAutomatic); err != nil {
		t.Fatal(err)
	}
	wait("D3")
	start := len(sim.ExtendedAccessoryCommands())
	s.ObserveStatus(station.Status{Connectivity: station.Degraded, TrackPower: "on"})
	s.ObserveStatus(station.Status{Connectivity: station.Online, TrackPower: "on"})
	wait("D3")
	records := sim.ExtendedAccessoryCommands()[start:]
	if len(records) < 2 || records[0].Command.Aspect != 0 {
		t.Fatal("direction reopened without dark boundary", records)
	}
	if err := db.ReleaseRoute(ctx, "r2", "owner"); err != nil {
		t.Fatal(err)
	}
	s.notify()
	wait("OFF")
}
