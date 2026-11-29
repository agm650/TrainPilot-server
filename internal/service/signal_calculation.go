package service

import (
	"reflect"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
)

func (s *SignalService) occupancySnapshot() OccupancySnapshot {
	if s.occupancy == nil {
		return OccupancySnapshot{Blocks: map[string]model.BlockOccupancy{}}
	}
	return s.occupancy.Snapshot()
}

func knownSignalOccupancy(snapshot OccupancySnapshot, blockID string) bool {
	value := snapshot.Blocks[blockID].State
	return value == model.OccupancyFree || value == model.OccupancyOccupied
}

// Caller holds mu. No database or transport access belongs in this calculation.
func (s *SignalService) calculateLocked(snapshot OccupancySnapshot) {
	inputs := make(map[string]BALSignalInput, len(s.entries))
	for id, r := range s.entries {
		route := s.routeSelectionLocked(r)
		selectedRoute := ""
		if route != nil {
			selectedRoute = route.RouteID
		}
		if selectedRoute != r.selectedRoute {
			s.invalidateLocked(r, "route_changed")
			r.selectedRoute = selectedRoute
		}
		available := s.usableLocked() && !s.emergencyStop && s.signalCommandErrorLocked(r, r.definition.FallbackAspect) == nil && !r.stopRequired
		protectionFree := true
		if r.profile.RuleSetID == model.SignalRuleSetProtectedBAL4 || r.profile.RuleSetID == model.SignalRuleSetDeclarative && route != nil {
			protectionFree = s.routeProtectionFreeLocked(r, route, snapshot)
		}
		occupancyKnown := r.profile.RuleSetID == model.SignalRuleSetDirection3 || knownSignalOccupancy(snapshot, r.definition.ProtectedBlockID)
		r.state.Synchronized = available && r.state.Error == nil && occupancyKnown && protectionFree && (route == nil || route.Reason == "")
		state := cloneSignalState(r.state)
		state.ComputedAspect = ""
		state.InhibitedReason = ""
		state.CalculationRevision = 0
		state.OccupancyRevision = 0
		routeBlocksFree := true
		if r.profile.RuleSetID == model.SignalRuleSetShunting2 {
			routeBlocksFree = s.routeBlocksFreeLocked(route, snapshot)
		}
		inputs[id] = BALSignalInput{Definition: r.definition, Profile: r.profile, Occupancy: snapshot.Blocks[r.definition.ProtectedBlockID].State, Available: available, State: state, Route: route, RouteBlocksFree: routeBlocksFree, ProtectionBlocksFree: protectionFree}
	}
	now := time.Now()
	for id, r := range s.entries {
		if r.profile.SelectionRules != nil {
			ctx := s.signalRuleContextLocked(r, snapshot)
			input := inputs[id]
			input.RuleFacts = ctx.facts
			decision := s.calculateDeclarativeLocked(r, input, ctx, now)
			input.DeclarativeDecision = &decision
			inputs[id] = input
		}
	}
	unchanged := reflect.DeepEqual(inputs, s.lastCalculationInputs)
	waiting := false
	for _, r := range s.entries {
		waiting = waiting || r.opening.candidate != "" || r.profile.SelectionRules != nil
	}
	if unchanged && !waiting {
		return
	}
	if !unchanged {
		s.lastCalculationInputs = inputs
		s.calculationRevision++
	}
	decisions := CalculateBAL(inputs)
	for id, r := range s.entries {
		decision := decisions[id]
		if r.state.CalculationRevision == 0 || r.state.ComputedAspect != decision.Aspect || r.state.OccupancyRevision != snapshot.Revision {
			r.state.CalculationRevision = s.calculationRevision
			r.state.OccupancyRevision = snapshot.Revision
		}
		r.state.ComputedAspect = decision.Aspect
		if r.definition.Mode != model.SignalModeAutomatic {
			continue
		}
		target := decision.Aspect
		if r.stopRequired || s.signalCommandErrorLocked(r, target) != nil {
			target = r.definition.FallbackAspect
		}
		routeID := ""
		if inputs[id].Route != nil {
			routeID = inputs[id].Route.RouteID
		}
		var delaying bool
		target, delaying = r.opening.apply(time.Now(), s.openingDelay, r.profile, r.state.DesiredAspect, target, routeID)
		if target != r.state.DesiredAspect {
			if r.cancel != nil {
				r.cancel()
				r.cancel = nil
			}
			r.generation++
			r.state.Pending = false
			r.fence = time.Now()
			r.state.DesiredAspect = target
			r.state.ReportedAspect = nil
			r.state.ReportQuality = nil
			s.notify()
		}
		r.state.InhibitedReason = decision.Reason
		if delaying {
			r.state.InhibitedReason = "opening_stability_wait"
		}
		if r.stopRequired {
			r.state.InhibitedReason = "synchronizing"
		}
	}
}
