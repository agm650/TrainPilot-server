package service

import (
	"context"
	"errors"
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

type initTurnoutFixture struct {
	*epochTurnoutQuery
	commands []station.AccessoryCommand
	failAt   int
}

func (d *initTurnoutFixture) InitializeBasicAccessory(ctx context.Context, c station.AccessoryCommand) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	d.commands = append(d.commands, c)
	if d.failAt == len(d.commands) {
		return errors.New("fixture refusal")
	}
	d.mu.Lock()
	s := d.states[c.Address]
	s.Prepared = true
	s.Ready = true
	s.Position = c.Position
	s.ObservationGeneration++
	d.states[c.Address] = s
	d.mu.Unlock()
	return nil
}
func (d *initTurnoutFixture) InvalidateBasicAccessory(address int) {
	d.mu.Lock()
	s := d.states[address]
	s.Ready = false
	d.states[address] = s
	d.mu.Unlock()
}
func TestExplicitTurnoutInitializationSequenceAndGuards(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(filepath.Join(t.TempDir(), "fixture.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	l := topologyfixture.ThreeWay()
	turnout := &l.Turnouts[0]
	id := turnout.ID
	turnout.InitializationSequence = []model.TurnoutInitializationStep{{EndpointID: "A", Position: station.AccessoryPosition1}, {EndpointID: "B", Position: station.AccessoryPosition1}}
	l.Blocks = []model.BlockDefinition{{ID: "block", Name: "Block", TurnoutIDs: []string{id}}}
	if err := db.ImportLayout(ctx, l, true); err != nil {
		t.Fatal(err)
	}
	sim := simulator.New()
	defer sim.Close()
	_ = sim.Connect(ctx)
	_ = sim.SetTrackPower(ctx, true)
	d := &initTurnoutFixture{epochTurnoutQuery: &epochTurnoutQuery{Simulator: sim, generation: 1, states: map[int]station.AccessorySynchronization{20: {Prepared: true}, 21: {Prepared: true}}}}
	bus := events.New()
	r := NewRailwayService(db, d, bus)
	r.occupancy = signalOccupancyFixture(t, db, bus)
	user := model.User{Role: model.RoleDispatcher}
	if err := r.InitializeTurnout(ctx, user, id, "right"); !errors.Is(err, ErrRouteOccupancyUnknown) {
		t.Fatal("unknown block accepted", err)
	}
	signalObserveBlock(t, r.occupancy, model.OccupancyOccupied, 1)
	if err := r.InitializeTurnout(ctx, user, id, "right"); !errors.Is(err, ErrRouteOccupied) {
		t.Fatal(err)
	}
	signalObserveBlock(t, r.occupancy, model.OccupancyFree, 2)
	if err := r.InitializeTurnout(ctx, model.User{Role: model.RoleViewer}, id, "right"); !errors.Is(err, ErrPermissionDenied) {
		t.Fatal(err)
	}
	if err := r.InitializeTurnout(ctx, user, id, "right"); err != nil {
		t.Fatal(err)
	}
	if len(d.commands) != 3 || d.commands[0].Address != 20 || d.commands[1].Address != 21 || d.commands[2].Position != station.AccessoryPosition2 {
		t.Fatal(d.commands)
	}
	// A matching target is still an explicit wire operation.
	before := len(d.commands)
	if err := r.InitializeTurnout(ctx, user, id, "right"); err != nil {
		t.Fatal(err)
	}
	if len(d.commands) <= before {
		t.Fatal("matching target was not reissued")
	}
	d.failAt = len(d.commands) + 1
	if err := r.InitializeTurnout(ctx, user, id, "straight"); err == nil {
		t.Fatal("partial failure succeeded")
	}
	items, err := r.Turnouts(ctx)
	if err != nil || items[0].Pending || items[0].CommandStatus != model.TurnoutCommandFailed || items[0].ReportedStatus != station.AccessoryReportUnknown {
		t.Fatal(items, err)
	}
	cancelled, cancel := context.WithTimeout(ctx, time.Nanosecond)
	defer cancel()
	if err := r.InitializeTurnout(cancelled, user, id, "straight"); err == nil {
		t.Fatal("canceled initialization succeeded")
	}
}

func TestInitializationSignalBarrierStopsAndInhibitsRelatedSignal(t *testing.T) {
	s, o, _, _ := automaticSignalFixture(t, false)
	observeAutomaticBlocks(t, o, 1, model.OccupancyFree, model.OccupancyFree, model.OccupancyFree)
	awaitAutomaticSignals(t, s, map[string]model.SignalAspectID{"a": "VL", "b": "VL", "c": "A"})
	definition := s.Signals()[0].Definition
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	release, err := s.beginTurnoutInitialization(ctx, []string{definition.ProtectedBlockID})
	if err != nil {
		t.Fatal(err)
	}
	state, err := s.State(definition.ID)
	if err != nil || state.CommandedAspect == nil || *state.CommandedAspect != definition.FallbackAspect {
		release()
		t.Fatal(state, err)
	}
	release()
	awaitAutomaticSignals(t, s, map[string]model.SignalAspectID{"a": "VL", "b": "VL", "c": "A"})
}
