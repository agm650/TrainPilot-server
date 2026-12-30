package service

import (
	"fmt"
	"strconv"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/store"
)

type signalTruth uint8

const (
	signalUnknown signalTruth = iota
	signalFalse
	signalTrue
)

func truth(value bool) signalTruth {
	if value {
		return signalTrue
	}
	return signalFalse
}

type signalFact struct {
	value string
	known bool
}
type signalRuleContext struct{ facts map[string]signalFact }

func conditionKey(c model.SignalCondition) string {
	t := model.SignalConditionTarget{}
	if c.Target != nil {
		t = *c.Target
	}
	offset := ""
	if t.Offset != nil {
		offset = strconv.Itoa(*t.Offset)
	}
	return fmt.Sprintf("%q|%q|%q|%q|%q|%q|%q", c.Type, c.Equals, offset, t.BlockID, t.RouteID, t.TurnoutID, t.SignalID)
}

func evaluateSignalCondition(c model.SignalCondition, ctx signalRuleContext, now time.Time, stable map[string]time.Time, key string) signalTruth {
	if c.All != nil {
		result := signalTrue
		for i, child := range c.All {
			v := evaluateSignalCondition(child, ctx, now, stable, fmt.Sprintf("%s/a%d", key, i))
			if v == signalFalse {
				result = signalFalse
			} else if v == signalUnknown && result != signalFalse {
				result = signalUnknown
			}
		}
		return result
	}
	if c.Any != nil {
		result := signalFalse
		for i, child := range c.Any {
			v := evaluateSignalCondition(child, ctx, now, stable, fmt.Sprintf("%s/o%d", key, i))
			if v == signalTrue {
				result = signalTrue
			} else if v == signalUnknown && result != signalTrue {
				result = signalUnknown
			}
		}
		return result
	}
	if c.Not != nil {
		v := evaluateSignalCondition(*c.Not, ctx, now, stable, key+"/n")
		if v == signalUnknown {
			return v
		}
		return truth(v == signalFalse)
	}
	if c.Type == "condition.stable" {
		v := evaluateSignalCondition(*c.Condition, ctx, now, stable, key+"/s")
		if v != signalTrue {
			delete(stable, key)
			return v
		}
		since, exists := stable[key]
		if !exists {
			stable[key] = now
			return signalUnknown
		}
		if now.Sub(since) < time.Duration(c.DurationMS)*time.Millisecond {
			return signalUnknown
		}
		return signalTrue
	}
	fact := ctx.facts[conditionKey(c)]
	if !fact.known {
		return signalUnknown
	}
	return truth(fact.value == c.Equals)
}

func (s *SignalService) signalRuleContextLocked(r *signalRuntime, snapshot OccupancySnapshot) signalRuleContext {
	ctx := signalRuleContext{facts: map[string]signalFact{}}
	selection := s.routeSelectionLocked(r)
	positions := map[string]string{}
	exit := ""
	pathUsable := true
	if selection != nil {
		pathUsable = selection.RouteID != "" && selection.Reason == ""
		if pathUsable {
			route := s.routing.Definitions[selection.RouteID]
			positions = route.TurnoutStates
			exit = route.ExitNodeID
		}
	}
	var blocks []string
	complete := false
	if s.ruleGraph != nil && pathUsable {
		path := s.ruleGraph.TraceSignalBlocks(r.definition.Placement, positions, exit, model.MaxSignalBlockOffset+2)
		blocks, complete = path.BlockIDs, path.Complete
	}
	resolveRoute := func(t model.SignalConditionTarget) string {
		if t.RouteID != "" {
			return t.RouteID
		}
		if selection != nil && selection.RouteID != "" {
			return selection.RouteID
		}
		if len(r.definition.Routes) == 1 {
			return r.definition.Routes[0].RouteID
		}
		return ""
	}
	_ = model.WalkSignalConditions(r.profile.SelectionRules, func(c model.SignalCondition) error {
		if c.Type == "" || c.Type == "condition.stable" {
			return nil
		}
		t := model.SignalConditionTarget{}
		if c.Target != nil {
			t = *c.Target
		}
		fact := signalFact{}
		switch c.Type {
		case "block.occupancy", "data.validity":
			id := t.BlockID
			if t.Offset != nil {
				if *t.Offset == 0 {
					id = r.definition.ProtectedBlockID
				} else if *t.Offset < len(blocks) {
					id = blocks[*t.Offset]
				}
			}
			state := model.OccupancyUnknown
			if id != "" {
				if block, found := snapshot.Blocks[id]; found && block.State.Valid() {
					state = block.State
				}
			}
			if c.Type == "data.validity" {
				fact = signalFact{"unknown", true}
				if state != model.OccupancyUnknown {
					fact.value = "known"
				}
			} else if c.Equals == "unknown" {
				fact = signalFact{string(state), true}
			} else {
				fact = signalFact{string(state), state != model.OccupancyUnknown}
			}
		case "route.state", "route.established", "route.conflict":
			id := resolveRoute(t)
			route, found := s.routing.Definitions[id]
			if found {
				switch c.Type {
				case "route.state":
					v, ok := s.routing.Routes[id]
					fact = signalFact{v.State, ok}
				case "route.established":
					guard := r.definition
					guard.Routes = []model.SignalRouteBinding{{RouteID: id}}
					v := SelectSignalRoute(guard, s.routing)
					established := v.Reason == "" && s.routeDirections[id][r.definition.Placement] && s.routeFreshReasonLocked(id) == ""
					fact = signalFact{strconv.FormatBool(established), true}
				case "route.conflict":
					fact = signalFact{strconv.FormatBool(signalRouteConflict(route, s.routing)), true}
				}
			}
		case "turnout.position":
			v, found := s.routing.Turnouts[t.TurnoutID]
			valid := found && !v.Pending && v.ReportedStatus == station.AccessoryReportKnown && v.Quality.Valid() && v.CommandStatus == model.TurnoutCommandSucceeded && s.freshTurnouts[t.TurnoutID] == v.ReportedPosition && s.turnoutObservationCurrentLocked(t.TurnoutID)
			fact = signalFact{v.ReportedPosition, valid}
		case "signal.aspect", "signal.role":
			other := s.entries[t.SignalID]
			if other != nil && other.state.CommandedAspect != nil && other.state.DesiredAspect == *other.state.CommandedAspect && !other.state.Pending && other.state.Synchronized && !other.stopRequired && other.state.Error == nil && (other.state.ReportedAspect == nil || *other.state.ReportedAspect == *other.state.CommandedAspect) {
				value := string(*other.state.CommandedAspect)
				if c.Type == "signal.role" {
					a, _ := other.profile.Aspect(*other.state.CommandedAspect)
					value = string(a.Role)
				}
				fact = signalFact{value, true}
			}
		case "path.direction":
			if selection != nil && selection.RouteID != "" && selection.Reason == "" {
				fact = signalFact{selection.RouteID, true}
			}
		case "path.end":
			fact = signalFact{strconv.FormatBool(complete && len(blocks) == 1), pathUsable && (complete || len(blocks) > 1)}
		case "station.availability":
			fact = signalFact{strconv.FormatBool(s.usableLocked() && !s.emergencyStop), true}
		case "operation.mode":
			fact = signalFact{string(r.definition.Mode), true}
		case "operator.request":
			fact = signalFact{string(r.state.DesiredAspect), r.definition.Mode == model.SignalModeManual}
		}
		// Equality is evaluated later, so explicit unknown tests have their own key.
		ctx.facts[conditionKey(c)] = fact
		return nil
	})
	return ctx
}

func signalRouteConflict(route model.RouteDefinition, snapshot store.SignalRoutingSnapshot) bool {
	for id, other := range snapshot.Definitions {
		if id == route.ID || (snapshot.Routes[id].State != "active" && snapshot.Routes[id].State != "reserved") {
			continue
		}
		if containsID(route.ConflictRouteIDs, id) || containsID(other.ConflictRouteIDs, route.ID) {
			return true
		}
		for _, id := range route.BlockIDs {
			if containsID(other.BlockIDs, id) {
				return true
			}
		}
		for id := range route.TurnoutStates {
			if _, found := other.TurnoutStates[id]; found {
				return true
			}
		}
	}
	return false
}

func (s *SignalService) calculateDeclarativeLocked(r *signalRuntime, input BALSignalInput, ctx signalRuleContext, now time.Time) BALDecision {
	fallback := BALDecision{Aspect: r.definition.FallbackAspect, Reason: "rule_fallback"}
	reset := func(reason string) BALDecision {
		r.ruleStable = map[string]time.Time{}
		return BALDecision{Aspect: fallback.Aspect, Reason: reason}
	}
	if !input.Available || input.State.Error != nil {
		return reset("station_or_endpoint_unavailable")
	}
	if input.Route != nil && input.Route.Reason != "" {
		return reset(input.Route.Reason)
	}
	if input.Occupancy == model.OccupancyUnknown || input.Occupancy == "" {
		return reset("protected_block_unknown")
	}
	if !input.ProtectionBlocksFree {
		return reset("route_protection_not_free")
	}
	if r.ruleStable == nil {
		r.ruleStable = map[string]time.Time{}
	}
	matched := ""
	target := fallback.Aspect
	unknownBeforeMatch := false
	var matchedCondition model.SignalCondition
	for _, rule := range r.profile.SelectionRules.Rules {
		v := evaluateSignalCondition(rule.When, ctx, now, r.ruleStable, rule.ID)
		if matched == "" && v == signalUnknown {
			unknownBeforeMatch = true
		}
		if matched == "" && v == signalTrue {
			matched, target = rule.ID, rule.AspectID
			matchedCondition = rule.When
		}
	}
	if matched == "" {
		return fallback
	}
	aspect, _ := r.profile.Aspect(target)
	if aspect.Role == model.SignalRoleProceed && (unknownBeforeMatch || !signalConditionDataKnown(matchedCondition, ctx)) {
		return BALDecision{Aspect: fallback.Aspect, Reason: "rule_data_unknown"}
	}
	if aspect.Role != model.SignalRoleStop && input.Occupancy != model.OccupancyFree {
		return reset("protected_block_not_free")
	}
	return BALDecision{Aspect: target, Reason: "rule:" + matched, Synchronized: true}
}

func signalConditionDataKnown(c model.SignalCondition, ctx signalRuleContext) bool {
	known := true
	_ = model.WalkSignalConditions(&model.SignalSelectionRules{Rules: []model.SignalSelectionRule{{When: c}}}, func(c model.SignalCondition) error {
		if c.Type == "" || c.Type == "condition.stable" {
			return nil
		}
		fact := ctx.facts[conditionKey(c)]
		if !fact.known || (c.Type == "block.occupancy" || c.Type == "data.validity") && fact.value == "unknown" {
			known = false
		}
		return nil
	})
	return known
}

func (s *SignalService) requestedRuleAspectLocked(r *signalRuntime, target model.SignalAspectID) model.SignalAspectID {
	snapshot := s.occupancySnapshot()
	ctx := s.signalRuleContextLocked(r, snapshot)
	_ = model.WalkSignalConditions(r.profile.SelectionRules, func(c model.SignalCondition) error {
		if c.Type == "operator.request" {
			ctx.facts[conditionKey(c)] = signalFact{string(target), true}
		}
		return nil
	})
	route := s.routeSelectionLocked(r)
	protectionFree := route == nil || s.routeProtectionFreeLocked(r, route, snapshot)
	input := BALSignalInput{Available: s.usableLocked() && !s.emergencyStop && !r.stopRequired, State: r.state, Route: route, Occupancy: snapshot.Blocks[r.definition.ProtectedBlockID].State, ProtectionBlocksFree: protectionFree}
	return s.calculateDeclarativeLocked(r, input, ctx, s.businessNow()).Aspect
}
