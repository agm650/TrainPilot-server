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

func ruleOccupancy(offset int, state string) model.SignalCondition {
	return model.SignalCondition{Type: "block.occupancy", Target: &model.SignalConditionTarget{Offset: &offset}, Equals: state}
}

func TestSignalRuleFactCatalogueUsesCurrentObservations(t *testing.T) {
	db, sim, bus := signalServiceFixture(t)
	s := NewSignalService(db, sim, bus, nil)
	s.configurationValid = true
	s.status = station.Status{Connectivity: station.Online, TrackPower: "on"}
	r := &signalRuntime{definition: model.SignalDefinition{ID: "s1", Mode: model.SignalModeManual, ProtectedBlockID: "block", Placement: model.SignalPlacement{TrackSectionID: "ab", EntryNodeID: "a"}, Routes: []model.SignalRouteBinding{{RouteID: "r", Downstream: model.SignalDownstream{Kind: model.SignalDownstreamTerminal, Aspect: "stop"}}}}, profile: declarativeTestProfile(), state: model.SignalState{DesiredAspect: "stop"}}
	stop := model.SignalAspectID("stop")
	other := &signalRuntime{profile: declarativeTestProfile(), state: model.SignalState{DesiredAspect: stop, CommandedAspect: &stop, Synchronized: true}}
	s.entries = map[string]*signalRuntime{"s1": r, "other": other}
	s.routing = store.SignalRoutingSnapshot{Definitions: map[string]model.RouteDefinition{"r": {ID: "r", BlockIDs: []string{"block"}, TurnoutStates: map[string]string{"t": "straight"}}}, Routes: map[string]model.Route{"r": {ID: "r", State: "active"}}, Turnouts: map[string]model.Turnout{"t": {ID: "t", DesiredPosition: "straight", ReportedPosition: "straight", ReportedStatus: station.AccessoryReportKnown, Quality: station.AccessoryReportStation, CommandStatus: model.TurnoutCommandSucceeded}}}
	s.routeDirections = map[string]map[model.SignalPlacement]bool{"r": {r.definition.Placement: true}}
	s.freshTurnouts = map[string]string{"t": "straight"}
	conditions := []model.SignalCondition{
		ruleOccupancy(0, "free"), {Type: "data.validity", Target: &model.SignalConditionTarget{BlockID: "next"}, Equals: "unknown"},
		{Type: "route.state", Equals: "active"}, {Type: "route.established", Equals: "true"}, {Type: "route.conflict", Equals: "false"},
		{Type: "turnout.position", Target: &model.SignalConditionTarget{TurnoutID: "t"}, Equals: "straight"},
		{Type: "signal.aspect", Target: &model.SignalConditionTarget{SignalID: "other"}, Equals: "stop"},
		{Type: "signal.role", Target: &model.SignalConditionTarget{SignalID: "other"}, Equals: "stop"},
		{Type: "path.direction", Equals: "r"}, {Type: "station.availability", Equals: "true"}, {Type: "operation.mode", Equals: "manual"}, {Type: "operator.request", Equals: "stop"},
	}
	r.profile.SelectionRules.Rules = nil
	for _, c := range conditions {
		r.profile.SelectionRules.Rules = append(r.profile.SelectionRules.Rules, model.SignalSelectionRule{ID: c.Type, When: c, AspectID: "clear"})
	}
	snapshot := OccupancySnapshot{Blocks: map[string]model.BlockOccupancy{"block": {State: model.OccupancyFree}, "next": {State: model.OccupancyUnknown}}}
	ctx := s.signalRuleContextLocked(r, snapshot)
	for _, c := range conditions {
		if got := evaluateSignalCondition(c, ctx, time.Now(), map[string]time.Time{}, c.Type); got != signalTrue {
			t.Fatal(c.Type, got, ctx.facts)
		}
	}
	other.state.Pending = true
	ctx = s.signalRuleContextLocked(r, snapshot)
	if evaluateSignalCondition(conditions[7], ctx, time.Now(), map[string]time.Time{}, "r") != signalUnknown {
		t.Fatal("pending signal treated as a stable observation")
	}
	turnout := s.routing.Turnouts["t"]
	turnout.Pending = true
	s.routing.Turnouts["t"] = turnout
	ctx = s.signalRuleContextLocked(r, snapshot)
	if evaluateSignalCondition(conditions[5], ctx, time.Now(), map[string]time.Time{}, "r") != signalUnknown {
		t.Fatal("pending turnout treated as an observed position")
	}
}

func TestDeclarativeNPlusTwoChangePreemptsQueuedOpening(t *testing.T) {
	s, o, sim, _ := automaticSignalFixture(t, false)
	ctx := context.Background()
	l, err := s.store.ExportLayout(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p := declarativeTestProfile()
	l.SignalProfiles = append(l.SignalProfiles, p)
	l.Signals[0].ProfileID = p.ID
	l.Signals[0].FallbackAspect = "stop"
	l.Signals[0].Endpoint.AspectCodes = map[model.SignalAspectID]int{"stop": 0, "warning": 7, "clear": 16}
	if err := s.ApplyLayout(ctx, func() error {
		return s.coordinator.MutateLayout(false, func() error { return sqliteFixtureRepository(s.store).ImportLayout(ctx, l, true) })
	}); err != nil {
		t.Fatal(err)
	}
	observeAutomaticBlocks(t, o, 1, model.OccupancyFree, model.OccupancyFree, model.OccupancyUnknown)
	awaitAutomaticSignals(t, s, map[string]model.SignalAspectID{"a": "stop", "b": "A", "c": "S"})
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
	observeAutomaticBlocks(t, o, 2, model.OccupancyFree, model.OccupancyFree, model.OccupancyFree)
	deadline := time.Now().Add(3 * time.Second)
	pending := false
	for time.Now().Before(deadline) {
		v, _ := s.State("a")
		if v.Pending && v.DesiredAspect == "clear" {
			pending = true
			break
		}
		time.Sleep(time.Millisecond)
	}
	if !pending {
		t.Fatal("opening was not queued")
	}
	observeAutomaticBlocks(t, o, 3, model.OccupancyFree, model.OccupancyFree, model.OccupancyOccupied)
	s.reconcile()
	release()
	release = nil
	awaitAutomaticSignals(t, s, map[string]model.SignalAspectID{"a": "warning", "b": "A", "c": "S"})
	for _, command := range sim.ExtendedAccessoryCommands()[start:] {
		if command.Command.Address == 1 && command.Command.Aspect == 16 {
			t.Fatal("superseded N+2 opening was sent", command)
		}
	}
}

func declarativeTestProfile() model.SignalProfile {
	return model.SignalProfile{ID: "generic", Name: "Generic", RuleSetID: model.SignalRuleSetDeclarative, FallbackAspect: "stop", Aspects: []model.SignalAspect{{ID: "stop", Name: "Stop", Role: model.SignalRoleStop}, {ID: "warning", Name: "Warning", Role: model.SignalRoleCaution}, {ID: "clear", Name: "Clear", Role: model.SignalRoleProceed}}, SelectionRules: &model.SignalSelectionRules{SchemaVersion: 1, FallbackAspectID: "stop", Rules: []model.SignalSelectionRule{
		{ID: "next-two-occupied", AspectID: "warning", When: model.SignalCondition{All: []model.SignalCondition{ruleOccupancy(0, "free"), ruleOccupancy(1, "free"), ruleOccupancy(2, "occupied")}}},
		{ID: "free", AspectID: "clear", When: model.SignalCondition{All: []model.SignalCondition{ruleOccupancy(0, "free"), ruleOccupancy(1, "free"), ruleOccupancy(2, "free")}}},
	}}}
}

func TestSignalRulesUseThreeValuedLogicAndStableConditions(t *testing.T) {
	base := ruleOccupancy(1, "occupied")
	known := signalRuleContext{facts: map[string]signalFact{conditionKey(base): {"occupied", true}}}
	unknown := signalRuleContext{facts: map[string]signalFact{}}
	for _, tc := range []struct {
		name string
		c    model.SignalCondition
		ctx  signalRuleContext
		want signalTruth
	}{{"true", base, known, signalTrue}, {"unknown", base, unknown, signalUnknown}, {"not-unknown", model.SignalCondition{Not: &base}, unknown, signalUnknown}, {"all", model.SignalCondition{All: []model.SignalCondition{base, base}}, known, signalTrue}, {"any", model.SignalCondition{Any: []model.SignalCondition{base, base}}, unknown, signalUnknown}} {
		t.Run(tc.name, func(t *testing.T) {
			if got := evaluateSignalCondition(tc.c, tc.ctx, time.Now(), map[string]time.Time{}, "r"); got != tc.want {
				t.Fatal(got)
			}
		})
	}
	stable := model.SignalCondition{Type: "condition.stable", DurationMS: 100, Condition: &base}
	clock := time.Now()
	starts := map[string]time.Time{}
	if evaluateSignalCondition(stable, known, clock, starts, "r") != signalUnknown || evaluateSignalCondition(stable, known, clock.Add(100*time.Millisecond), starts, "r") != signalTrue {
		t.Fatal("stable interval not respected")
	}
	if evaluateSignalCondition(stable, unknown, clock.Add(time.Second), starts, "r") != signalUnknown || len(starts) != 0 {
		t.Fatal("unknown did not reset stability")
	}
}

func TestDeclarativeUnknownCannotFallThroughToProceed(t *testing.T) {
	p := declarativeTestProfile()
	first := ruleOccupancy(1, "occupied")
	second := ruleOccupancy(0, "free")
	p.SelectionRules.Rules = []model.SignalSelectionRule{{ID: "stop-if-occupied", When: first, AspectID: "stop"}, {ID: "otherwise", When: second, AspectID: "clear"}}
	r := &signalRuntime{definition: model.SignalDefinition{FallbackAspect: "stop", ProtectedBlockID: "block"}, profile: p}
	s := &SignalService{}
	input := BALSignalInput{Available: true, Occupancy: model.OccupancyFree, ProtectionBlocksFree: true}
	ctx := signalRuleContext{facts: map[string]signalFact{conditionKey(second): {"free", true}}}
	if got := s.calculateDeclarativeLocked(r, input, ctx, time.Now()); got.Aspect != "stop" {
		t.Fatal("unknown high-priority stop fell through", got)
	}
	ctx.facts[conditionKey(first)] = signalFact{"free", true}
	if got := s.calculateDeclarativeLocked(r, input, ctx, time.Now()); got.Aspect != "clear" {
		t.Fatal("known free did not clear", got)
	}
	unknown := ruleOccupancy(1, "unknown")
	p.SelectionRules.Rules = []model.SignalSelectionRule{{ID: "unknown-to-clear", When: unknown, AspectID: "clear"}}
	r.profile = p
	ctx.facts[conditionKey(unknown)] = signalFact{"unknown", true}
	if got := s.calculateDeclarativeLocked(r, input, ctx, time.Now()); got.Aspect != "stop" {
		t.Fatal("explicit unknown permitted a proceed aspect", got)
	}
}

func TestDeclarativePriorityWaitDoesNotResetStableCondition(t *testing.T) {
	p := declarativeTestProfile()
	free := ruleOccupancy(0, "free")
	stable := model.SignalCondition{Type: "condition.stable", Condition: &free, DurationMS: 500}
	p.SelectionRules.Rules = []model.SignalSelectionRule{
		{ID: "stable-warning", When: stable, AspectID: "warning"},
		{ID: "otherwise-clear", When: free, AspectID: "clear"},
	}
	r := &signalRuntime{definition: model.SignalDefinition{FallbackAspect: "stop"}, profile: p}
	s := &SignalService{}
	ctx := signalRuleContext{facts: map[string]signalFact{conditionKey(free): {"free", true}}}
	input := BALSignalInput{Available: true, Occupancy: model.OccupancyFree, ProtectionBlocksFree: true}
	now := time.Now()
	if got := s.calculateDeclarativeLocked(r, input, ctx, now); got.Aspect != "stop" {
		t.Fatal("pending high-priority stability permitted an opening", got)
	}
	if got := s.calculateDeclarativeLocked(r, input, ctx, now.Add(500*time.Millisecond)); got.Aspect != "warning" {
		t.Fatal("priority wait reset the stability clock", got)
	}
}

func TestDeclarativeSignalUsesNPlusTwoAndFencesRecovery(t *testing.T) {
	s, o, sim, _ := automaticSignalFixture(t, false)
	ctx := context.Background()
	l, err := s.store.ExportLayout(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p := declarativeTestProfile()
	l.SignalProfiles = append(l.SignalProfiles, p)
	l.Signals[0].ProfileID = p.ID
	l.Signals[0].FallbackAspect = "stop"
	l.Signals[0].Endpoint.AspectCodes = map[model.SignalAspectID]int{"stop": 0, "warning": 7, "clear": 16}
	if err := s.ApplyLayout(ctx, func() error {
		return s.coordinator.MutateLayout(false, func() error { return sqliteFixtureRepository(s.store).ImportLayout(ctx, l, true) })
	}); err != nil {
		t.Fatal(err)
	}
	observeAutomaticBlocks(t, o, 1, model.OccupancyFree, model.OccupancyFree, model.OccupancyOccupied)
	awaitAutomaticSignals(t, s, map[string]model.SignalAspectID{"a": "warning", "b": "A", "c": "S"})
	observeAutomaticBlocks(t, o, 2, model.OccupancyFree, model.OccupancyFree, model.OccupancyFree)
	awaitAutomaticSignals(t, s, map[string]model.SignalAspectID{"a": "clear", "b": "VL", "c": "A"})
	observeAutomaticBlocks(t, o, 3, model.OccupancyFree, model.OccupancyFree, model.OccupancyUnknown)
	awaitAutomaticSignals(t, s, map[string]model.SignalAspectID{"a": "stop", "b": "A", "c": "S"})
	start := len(sim.ExtendedAccessoryCommands())
	s.ObserveStatus(station.Status{Connectivity: station.Degraded, TrackPower: "on"})
	s.ObserveStatus(station.Status{Connectivity: station.Online, TrackPower: "on"})
	awaitAutomaticSignals(t, s, map[string]model.SignalAspectID{"a": "stop", "b": "A", "c": "S"})
	for _, command := range sim.ExtendedAccessoryCommands()[start:] {
		if command.Command.Address == 1 && command.Command.Aspect != 0 {
			t.Fatal("stale opening replayed", command)
		}
	}
}

func TestDeclarativeManualOperatorRequestUsesExistingCommand(t *testing.T) {
	db, sim, bus := signalServiceFixture(t)
	ctx := context.Background()
	l, err := db.ExportLayout(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p := declarativeTestProfile()
	p.SelectionRules.Rules = []model.SignalSelectionRule{{ID: "request", AspectID: "clear", When: model.SignalCondition{All: []model.SignalCondition{ruleOccupancy(0, "free"), {Type: "operator.request", Equals: "clear"}}}}}
	l.SignalProfiles = []model.SignalProfile{p}
	l.Signals[0].ProfileID = p.ID
	l.Signals[0].FallbackAspect = "stop"
	l.Signals[0].Downstream.Aspect = "stop"
	l.Signals[0].Endpoint.AspectCodes = map[model.SignalAspectID]int{"stop": 0, "warning": 7, "clear": 16}
	if err := db.ImportLayout(ctx, l, true); err != nil {
		t.Fatal(err)
	}
	o := signalOccupancyFixture(t, db, bus)
	signalObserveBlock(t, o, model.OccupancyFree, 1)
	_ = sim.SetTrackPower(ctx, true)
	s := NewSignalService(db, sim, bus, o)
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	awaitSignal(t, s, func(v model.SignalState) bool {
		return !v.Pending && v.CommandedAspect != nil && *v.CommandedAspect == "stop"
	})
	if err := s.CommandAspect(ctx, signalDispatcher, "s1", "warning"); !errors.Is(err, ErrSignalUnsafe) {
		t.Fatal("unmatched manual aspect accepted", err)
	}
	if err := s.CommandAspect(ctx, signalDispatcher, "s1", "clear"); err != nil {
		t.Fatal(err)
	}
	signalObserveBlock(t, o, model.OccupancyOccupied, 2)
	awaitSignal(t, s, func(v model.SignalState) bool {
		return !v.Pending && v.CommandedAspect != nil && *v.CommandedAspect == "stop"
	})
	signalObserveBlock(t, o, model.OccupancyFree, 3)
	s.reconcile()
	v, _ := s.State("s1")
	if v.DesiredAspect != "stop" {
		t.Fatal("old authorization replayed", v)
	}
}
