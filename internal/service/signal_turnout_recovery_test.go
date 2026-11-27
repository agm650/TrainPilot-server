package service

import (
	"context"
	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/model/turnoutfixture"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/station/simulator"
	"github.com/agm650/TrainPilot-server/internal/store"
	"testing"
	"time"
)

type partialTurnoutQuery struct {
	*simulator.Simulator
	missing int
}

func (d *partialTurnoutQuery) QueryBasicAccessory(ctx context.Context, address int) (station.AccessoryStateEvent, error) {
	e := station.AccessoryStateEvent{Address: address, ObservedAt: time.Now(), Quality: station.AccessoryReportStation, State: station.AccessoryReportKnown, Position: station.AccessoryPosition1}
	if address == d.missing {
		e.State = station.AccessoryReportUnknown
		e.Position = ""
	}
	return e, nil
}

func TestSignalTurnoutProbeNeverMergesPartialRounds(t *testing.T) {
	sim := simulator.New()
	defer sim.Close()
	_ = sim.Connect(context.Background())
	_ = sim.SetTrackPower(context.Background(), true)
	driver := &partialTurnoutQuery{Simulator: sim, missing: 21}
	s := NewSignalService(nil, driver, events.New(), nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.ctx = ctx
	s.configurationValid = true
	s.status = station.Status{Connectivity: station.Online, TrackPower: "on"}
	d := turnoutfixture.ThreeWay()
	s.turnoutDefinitions = map[string]model.Turnout{d.ID: d}
	s.routing = store.SignalRoutingSnapshot{Definitions: map[string]model.RouteDefinition{"r": {ID: "r", TurnoutStates: map[string]string{d.ID: "straight"}}}, Routes: map[string]model.Route{"r": {ID: "r", State: "active"}}, Turnouts: map[string]model.Turnout{d.ID: d}}
	s.resetRouteObservationsLocked()
	probe := func() {
		t.Helper()
		s.mu.Lock()
		s.turnoutRetryAt = map[string]time.Time{}
		s.startTurnoutProbeLocked()
		s.mu.Unlock()
		s.wg.Wait()
	}
	probe()
	if s.freshTurnouts[d.ID] != "" {
		t.Fatal("partial first round accepted")
	}
	driver.missing = 20
	probe()
	if s.freshTurnouts[d.ID] != "" {
		t.Fatal("merged endpoints across partial rounds")
	}
	driver.missing = 0
	probe()
	if s.freshTurnouts[d.ID] != "straight" {
		t.Fatal("complete round not accepted", s.freshTurnouts)
	}
	s.resetRouteObservationsLocked()
	if s.freshTurnouts[d.ID] != "" {
		t.Fatal("old epoch reused")
	}
}

func TestSignalResyncPacingIsCancelableAndNeverDelaysStop(t *testing.T) {
	s := NewSignalService(nil, nil, nil, nil)
	s.lastResyncWrite = time.Now()
	s.resyncInterval = time.Hour
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.waitSignalResync(&signalJob{ctx: ctx, resync: true}); err != context.Canceled {
		t.Fatal(err)
	}
	if err := s.waitSignalResync(&signalJob{ctx: ctx, resync: true, restrictive: true}); err != nil {
		t.Fatal("STOP paced", err)
	}
	if err := s.SetResyncInterval(-time.Millisecond); err == nil {
		t.Fatal("negative pacing accepted")
	}
	if err := s.SetResyncInterval(0); err != nil {
		t.Fatal(err)
	}
}
