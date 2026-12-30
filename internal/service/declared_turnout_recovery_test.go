package service

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/model/topologyfixture"
	"github.com/agm650/TrainPilot-server/internal/model/turnoutfixture"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/station/simulator"
	"github.com/agm650/TrainPilot-server/internal/store"
)

type epochTurnoutQuery struct {
	*simulator.Simulator
	mu           sync.Mutex
	generation   uint64
	states       map[int]station.AccessorySynchronization
	changeDuring int
}

func TestDeclaredSignalRemainsStopUntilExplicitReinitialization(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(filepath.Join(t.TempDir(), "fixture.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	l := topologyfixture.Simple()
	tid := l.Turnouts[0].ID
	address := l.Turnouts[0].Endpoints[0].LinearAddress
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
	}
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
	driver := &epochTurnoutQuery{Simulator: sim, generation: 1, states: map[int]station.AccessorySynchronization{address: {Prepared: true, Ready: false, BindingGeneration: 1, ObservationGeneration: 1, Position: station.AccessoryPosition1}}}
	bus := events.New()
	occupancy := signalOccupancyFixture(t, db, bus)
	signalObserveBlock(t, occupancy, model.OccupancyFree, 1)
	s := NewSignalService(db, driver, bus, occupancy)
	_ = s.SetOpeningDelay(0)
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	awaitSignal(t, s, func(v model.SignalState) bool {
		return !v.Pending && v.CommandedAspect != nil && *v.CommandedAspect == "S" && v.InhibitedReason == "route_turnout_resynchronizing"
	})
	initialize := func() {
		driver.mu.Lock()
		state := driver.states[address]
		state.Ready = true
		state.ObservationGeneration++
		driver.states[address] = state
		driver.mu.Unlock()
		s.notify()
	}
	initialize()
	awaitSignal(t, s, func(v model.SignalState) bool {
		return !v.Pending && v.CommandedAspect != nil && *v.CommandedAspect == "A"
	})
	// Model a missed short power pulse: status stays ONLINE/ON, but endpoint
	// continuity is lost. A cached successful query must still cease to authorize.
	driver.mu.Lock()
	state := driver.states[address]
	state.Ready = false
	state.ObservationGeneration++
	driver.states[address] = state
	driver.mu.Unlock()
	s.notify()
	awaitSignal(t, s, func(v model.SignalState) bool {
		return !v.Pending && v.CommandedAspect != nil && *v.CommandedAspect == "S"
	})
	initialize()
	awaitSignal(t, s, func(v model.SignalState) bool {
		return !v.Pending && v.CommandedAspect != nil && *v.CommandedAspect == "A"
	})
}

func (d *epochTurnoutQuery) BasicAccessorySynchronization(address int) station.AccessorySynchronization {
	d.mu.Lock()
	defer d.mu.Unlock()
	state := d.states[address]
	state.Managed = true
	if state.TurnoutID == "" {
		switch address {
		case 20:
			state.TurnoutID, state.EndpointID = "triple", "A"
		case 21:
			state.TurnoutID, state.EndpointID = "triple", "B"
		case 30:
			state.TurnoutID, state.EndpointID = "double-slip", "A"
		case 31:
			state.TurnoutID, state.EndpointID = "double-slip", "B"
		default:
			state.TurnoutID, state.EndpointID = "simple", "A"
		}
	}
	state.Generation = d.generation
	return state
}
func (d *epochTurnoutQuery) QueryBasicAccessory(ctx context.Context, address int) (station.AccessoryStateEvent, error) {
	if err := ctx.Err(); err != nil {
		return station.AccessoryStateEvent{}, err
	}
	d.mu.Lock()
	if d.changeDuring == address {
		d.generation++
		d.changeDuring = 0
	}
	state := d.states[address]
	d.mu.Unlock()
	event := station.AccessoryStateEvent{Address: address, State: station.AccessoryReportUnknown, Quality: station.AccessoryReportStation, ObservedAt: time.Now()}
	if state.Ready {
		event.State = station.AccessoryReportKnown
		event.Position = state.Position
	}
	return event, nil
}

func TestDeclaredCompoundRecoveryRequiresCurrentCompleteEpochAndInitialization(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sim := simulator.New()
	defer sim.Close()
	_ = sim.Connect(ctx)
	_ = sim.SetTrackPower(ctx, true)
	driver := &epochTurnoutQuery{Simulator: sim, generation: 1, states: map[int]station.AccessorySynchronization{}, changeDuring: 21}
	for _, address := range []int{20, 21, 30, 31} {
		driver.states[address] = station.AccessorySynchronization{Managed: true, Prepared: true, Ready: true, BindingGeneration: 1, ObservationGeneration: 1, Position: station.AccessoryPosition1}
	}
	s := NewSignalService(nil, driver, events.New(), nil)
	s.ctx = ctx
	s.configurationValid = true
	s.status = station.Status{Connectivity: station.Online, TrackPower: "on"}
	d := turnoutfixture.ThreeWay()
	other := turnoutfixture.DoubleSlip()
	s.turnoutDefinitions = map[string]model.Turnout{d.ID: d, other.ID: other}
	s.routing = store.SignalRoutingSnapshot{Definitions: map[string]model.RouteDefinition{"r": {ID: "r", TurnoutStates: map[string]string{d.ID: "straight"}}}, Routes: map[string]model.Route{"r": {ID: "r", State: "active"}}, Turnouts: map[string]model.Turnout{d.ID: d}}
	s.resetRouteObservationsLocked()
	probe := func() {
		s.mu.Lock()
		s.turnoutRetryAt = map[string]time.Time{}
		s.startTurnoutProbeLocked()
		s.mu.Unlock()
		s.wg.Wait()
	}
	probe()
	if s.freshTurnouts[d.ID] != "" {
		t.Fatal("compound round mixed station epochs")
	}
	probe()
	if s.routeFreshReasonLocked("r") != "" {
		t.Fatal("complete stable round was rejected", s.freshTurnouts)
	}
	// A local loss of initialization must not discard an independent route.
	s.routing.Definitions["other"] = model.RouteDefinition{ID: "other", TurnoutStates: map[string]string{other.ID: "route_a"}}
	s.freshTurnouts[other.ID] = "route_a"
	s.freshTurnoutSynchronization[other.ID] = map[int]station.AccessorySynchronization{30: driver.BasicAccessorySynchronization(30), 31: driver.BasicAccessorySynchronization(31)}
	driver.mu.Lock()
	state := driver.states[20]
	state.Ready = false
	state.ObservationGeneration++
	driver.states[20] = state
	driver.mu.Unlock()
	if s.routeFreshReasonLocked("r") != "route_turnout_resynchronizing" || s.routeFreshReasonLocked("other") != "" {
		t.Fatal("local readiness loss was not isolated")
	}
	probe()
	if s.routeFreshReasonLocked("r") == "" {
		t.Fatal("readback lifted explicit initialization requirement")
	}
	driver.mu.Lock()
	state.Ready = true
	state.ObservationGeneration++
	driver.states[20] = state
	driver.mu.Unlock()
	probe()
	if s.routeFreshReasonLocked("r") != "" {
		t.Fatal("explicitly initialized route did not recover")
	}
	// Even an unchanged logical position is stale after a new station epoch.
	driver.mu.Lock()
	driver.generation++
	driver.mu.Unlock()
	if s.routeFreshReasonLocked("r") == "" {
		t.Fatal("cached position survived a new connection epoch")
	}
}

func TestDeclaredSnapshotsUseLiveReadyEpochInsteadOfPersistedPosition(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(filepath.Join(t.TempDir(), "fixture.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	d := turnoutfixture.ThreeWay()
	if err := db.ImportLayout(ctx, model.LayoutDefinition{Turnouts: []model.Turnout{d}}, true); err != nil {
		t.Fatal(err)
	}
	if err := db.SetTurnoutState(ctx, d.ID, "straight"); err != nil {
		t.Fatal(err)
	}
	sim := simulator.New()
	defer sim.Close()
	driver := &epochTurnoutQuery{Simulator: sim, generation: 1, states: map[int]station.AccessorySynchronization{
		20: {Prepared: true, Ready: true, ObservationGeneration: 1, Position: station.AccessoryPosition1},
		21: {Prepared: true, Ready: false, ObservationGeneration: 1, Position: station.AccessoryPosition1},
	}}
	r := NewRailwayService(db, driver, events.New())
	items, err := r.Turnouts(ctx)
	if err != nil || len(items) != 1 || items[0].ReportedStatus != station.AccessoryReportUnknown || items[0].ReportedPosition != "" {
		t.Fatal(items, err)
	}
	driver.mu.Lock()
	state := driver.states[21]
	state.Ready = true
	state.Position = station.AccessoryPosition2
	state.ObservationGeneration++
	driver.states[21] = state
	driver.mu.Unlock()
	items, err = r.Turnouts(ctx)
	if err != nil || items[0].ReportedPosition != "right" || items[0].Quality != station.AccessoryReportStation {
		t.Fatal("live station state was not projected", items, err)
	}
	stored, err := db.GetTurnout(ctx, d.ID)
	if err != nil || stored.ReportedPosition != "straight" {
		t.Fatal("read view mutated persistence", stored, err)
	}
	driver.mu.Lock()
	state = driver.states[20]
	state.TurnoutID = "previous-owner"
	state.EndpointID = "A"
	driver.states[20] = state
	driver.mu.Unlock()
	items, err = r.Turnouts(ctx)
	if err != nil || items[0].ReportedStatus != station.AccessoryReportUnknown {
		t.Fatal("old owner's observation survived remapping", items, err)
	}
	if err := r.validateDeclaredTurnoutBindings(d, true); !errors.Is(err, station.ErrUnsupported) {
		t.Fatal("old output identity was commandable", err)
	}
}
