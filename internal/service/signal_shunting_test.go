package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/store"
)

func TestShuntingAuthorizationOccupancyAndTurnoutMatrix(t *testing.T) {
	p := model.SNCFManoeuvre2Profile()
	d := model.SignalDefinition{ID: "m", Name: "M", ProfileID: p.ID, Placement: model.SignalPlacement{TrackSectionID: "ab", EntryNodeID: "a"}, ProtectedBlockID: "block",
		Routes:   []model.SignalRouteBinding{{RouteID: "r", Downstream: model.SignalDownstream{Kind: model.SignalDownstreamTerminal, Aspect: "Cv"}}},
		Endpoint: model.SignalEndpoint{Kind: model.SignalEndpointDCCExtended, LinearAddress: 1, AspectCodes: map[model.SignalAspectID]int{"Cv": 8, "M": 17}}}
	for _, authorized := range []bool{false, true} {
		for _, occupancy := range []model.OccupancyState{model.OccupancyFree, model.OccupancyOccupied, model.OccupancyUnknown} {
			for _, kind := range []string{"ready", "unknown", "wrong", "pending", "conflict", "idle", "other-zone", "offline"} {
				snapshot := store.SignalRoutingSnapshot{Definitions: map[string]model.RouteDefinition{"r": {ID: "r", BlockIDs: []string{"block"}, TurnoutStates: map[string]string{"t": "straight"}}}, Routes: map[string]model.Route{"r": {ID: "r", State: "active"}}, Turnouts: map[string]model.Turnout{"t": {ID: "t", DesiredPosition: "straight", ReportedPosition: "straight", ReportedStatus: station.AccessoryReportKnown, Quality: station.AccessoryReportStation, CommandStatus: model.TurnoutCommandSucceeded}}}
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
				case "idle":
					snapshot.Routes["r"] = model.Route{ID: "r", State: "idle"}
				}
				snapshot.Turnouts["t"] = turnout
				route := SelectSignalRoute(d, snapshot)
				requested := model.SignalAspectID("Cv")
				if authorized {
					requested = "M"
				}
				input := BALSignalInput{Definition: d, Profile: p, Occupancy: occupancy, Available: kind != "offline", State: model.SignalState{DesiredAspect: requested}, Route: &route, RouteBlocksFree: kind != "other-zone"}
				got := CalculateBAL(map[string]BALSignalInput{"m": input})["m"]
				want := model.SignalAspectID("Cv")
				if authorized && occupancy == model.OccupancyFree && kind == "ready" {
					want = "M"
				}
				if got.Aspect != want {
					t.Fatalf("authorized=%v occupancy=%s kind=%s got=%+v", authorized, occupancy, kind, got)
				}
			}
		}
	}
}

func TestShuntingManualAuthorizationIsRevokedAndNeverReplayed(t *testing.T) {
	for _, routed := range []bool{false, true} {
		t.Run(map[bool]string{false: "standalone", true: "routed"}[routed], func(t *testing.T) {
			ctx := context.Background()
			db, sim, bus := signalServiceFixture(t)
			l, err := db.ExportLayout(ctx)
			if err != nil {
				t.Fatal(err)
			}
			p := model.SNCFManoeuvre2Profile()
			l.SignalProfiles = []model.SignalProfile{p}
			d := &l.Signals[0]
			d.ProfileID, d.FallbackAspect = p.ID, "Cv"
			d.Downstream.Aspect = "Cv"
			d.Endpoint.AspectCodes = map[model.SignalAspectID]int{"Cv": 8, "M": 17}
			if routed {
				l.TopologyNodes[1].Kind = model.TopologyNodeJoint
				l.TopologyNodes = append(l.TopologyNodes, model.TopologyNode{ID: "c", Kind: model.TopologyNodeBoundary})
				l.TrackSections = append(l.TrackSections, model.TrackSection{ID: "bc", Name: "BC", NodeAID: "b", NodeBID: "c"})
				l.Blocks = append(l.Blocks, model.BlockDefinition{ID: "next", Name: "Next", TrackSectionIDs: []string{"bc"}})
				l.Routes = []model.RouteDefinition{{ID: "r", Name: "Route", EntryNodeID: "a", ExitNodeID: "c", BlockIDs: []string{"block", "next"}}}
				d.Routes = []model.SignalRouteBinding{{RouteID: "r", Downstream: d.Downstream}}
				d.Downstream = model.SignalDownstream{}
			}
			if err := db.ImportLayout(ctx, l, true); err != nil {
				t.Fatal(err)
			}
			o := signalOccupancyFixture(t, db, bus)
			if routed {
				if err := db.SetOccupancySensorMapping(ctx, model.OccupancySensorMapping{ProviderID: "external", SensorID: "next", BlockID: "next"}); err != nil {
					t.Fatal(err)
				}
			}
			observe := func(seq uint64, state model.OccupancyState) {
				t.Helper()
				signalObserveBlock(t, o, state, seq)
				if routed {
					if err := o.Observe(ctx, model.OccupancyObservation{ProviderID: "external", SensorID: "next", State: model.OccupancyFree, Sequence: seq, ObservedAt: time.Now()}); err != nil {
						t.Fatal(err)
					}
				}
			}
			_ = sim.SetTrackPower(ctx, true)
			s := NewSignalService(db, sim, bus, o)
			if err := s.Start(ctx); err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			closed := func(v model.SignalState) bool {
				return !v.Pending && v.CommandedAspect != nil && *v.CommandedAspect == "Cv"
			}
			awaitSignal(t, s, closed)
			observe(1, model.OccupancyFree)
			if routed {
				if err := s.CommandAspect(ctx, signalDispatcher, "s1", "M"); !errors.Is(err, ErrSignalUnsafe) {
					t.Fatal("opening on inactive route", err)
				}
				if err := db.ReserveRoute(ctx, "r", "owner"); err != nil {
					t.Fatal(err)
				}
				if err := db.ActivateRoute(ctx, "r", "owner"); err != nil {
					t.Fatal(err)
				}
				s.notify()
				awaitSignal(t, s, func(v model.SignalState) bool { return closed(v) && v.Synchronized })
			}
			awaitSignal(t, s, closed)
			if err := s.CommandAspect(ctx, signalDispatcher, "s1", "M"); err != nil {
				t.Fatal(err)
			}
			if err := s.CommandAspect(ctx, signalDispatcher, "s1", "Cv"); err != nil {
				t.Fatal(err)
			}
			awaitSignal(t, s, closed)
			if err := s.CommandAspect(ctx, signalDispatcher, "s1", "M"); err != nil {
				t.Fatal(err)
			}
			if routed {
				if err := o.Observe(ctx, model.OccupancyObservation{ProviderID: "external", SensorID: "next", State: model.OccupancyOccupied, Sequence: 2, ObservedAt: time.Now()}); err != nil {
					t.Fatal(err)
				}
			} else {
				signalObserveBlock(t, o, model.OccupancyOccupied, 2)
			}
			awaitSignal(t, s, closed)
			observe(3, model.OccupancyFree)
			s.reconcile()
			if state, _ := s.State("s1"); state.DesiredAspect != "Cv" {
				t.Fatal("freedom replayed old authorization", state)
			}
			if err := s.CommandAspect(ctx, signalDispatcher, "s1", "M"); err != nil {
				t.Fatal(err)
			}
			s.ObserveStatus(station.Status{Connectivity: station.Degraded, TrackPower: "on"})
			s.ObserveStatus(station.Status{Connectivity: station.Online, TrackPower: "on"})
			awaitSignal(t, s, closed)
			if routed {
				if err := s.CommandAspect(ctx, signalDispatcher, "s1", "M"); err != nil {
					t.Fatal(err)
				}
				if err := db.ReleaseRoute(ctx, "r", "owner"); err != nil {
					t.Fatal(err)
				}
				s.notify()
				awaitSignal(t, s, closed)
			}
			s.Close()
			if err := s.Start(ctx); err != nil {
				t.Fatal(err)
			}
			awaitSignal(t, s, closed)
		})
	}
}
