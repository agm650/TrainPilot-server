package service

import "github.com/agm650/TrainPilot-server/internal/model"

// BALSignalInput belongs to one coherent calculation snapshot. Available
// includes station, power, configuration and endpoint validity. State must be
// from the current synchronization generation, never restored from persistence.
type BALSignalInput struct {
	RuleFacts            map[string]signalFact
	DeclarativeDecision  *BALDecision
	Definition           model.SignalDefinition
	Profile              model.SignalProfile
	Occupancy            model.OccupancyState
	Available            bool
	State                model.SignalState
	Route                *SignalRouteSelection
	RouteBlocksFree      bool
	ProtectionBlocksFree bool
}

type BALDecision struct {
	Aspect       model.SignalAspectID
	Reason       string
	Synchronized bool
}

// CalculateBAL has no clock, transport, store or mutation. Two bounded passes
// suffice: a downstream stop depends on its own protected block, not recursive
// graph traversal. Opening further requires a usable downstream command already
// sent in this generation. Later successful writes trigger another calculation.
func CalculateBAL(inputs map[string]BALSignalInput) map[string]BALDecision {
	base := make(map[string]BALDecision, len(inputs))
	normalized := make(map[string]BALSignalInput, len(inputs))
	for id, input := range inputs {
		decision := BALDecision{Aspect: input.Profile.FallbackAspect, Reason: "invalid_configuration"}
		definition, err := model.NormalizeSignalDefinition(input.Definition, input.Profile)
		if err != nil || definition.ID != id {
			base[id] = decision
			continue
		}
		routeReason := ""
		if input.Route != nil {
			routeReason = input.Route.Reason
		}
		if len(definition.Routes) > 0 {
			routeReason = "route_not_established"
			if input.Route != nil {
				routeReason = input.Route.Reason
				bound := false
				for _, binding := range definition.Routes {
					if binding.RouteID == input.Route.RouteID && binding.Downstream == input.Route.Downstream && binding.Indication == input.Route.Indication {
						bound = true
					}
				}
				if !bound && routeReason == "" {
					routeReason = "route_unavailable"
				}
				if routeReason == "" {
					definition.Downstream = input.Route.Downstream
					definition.Routes = nil
				}
			}
		}
		input.Definition = definition
		normalized[id] = input
		decision.Aspect = definition.FallbackAspect
		switch {
		case !input.Available:
			decision.Reason = "station_or_endpoint_unavailable"
		case input.State.Error != nil:
			decision.Reason = "command_failed"
		case routeReason != "":
			decision.Reason = routeReason
		case input.Profile.RuleSetID == model.SignalRuleSetDeclarative && input.DeclarativeDecision != nil:
			decision = *input.DeclarativeDecision
		case input.Profile.RuleSetID == model.SignalRuleSetProtectedBAL4 && !input.ProtectionBlocksFree:
			decision.Reason = "route_protection_not_free"
		case input.Profile.RuleSetID == model.SignalRuleSetDirection3:
			decision.Reason = "direction_unavailable"
			if input.Route != nil {
				if aspect, found := input.Profile.Aspect(input.Route.Indication); found && aspect.Role == model.SignalRoleOther {
					decision = BALDecision{Aspect: aspect.ID, Reason: "direction_established", Synchronized: true}
				}
			}
		case definition.Downstream.Kind == model.SignalDownstreamSignal && inputs[definition.Downstream.SignalID].Definition.ID == "":
		case input.Occupancy == model.OccupancyOccupied:
			if input.Profile.RuleSetID == model.SignalRuleSetProtectedBAL4 {
				decision.Aspect = input.Profile.OccupiedBlockAspect()
			}
			decision.Reason = "protected_block_occupied"
			decision.Synchronized = true
		case input.Occupancy != model.OccupancyFree:
			decision.Reason = "protected_block_unknown"
		case input.Profile.RuleSetID == model.SignalRuleSetShunting2:
			decision.Reason = "manual_authorization_required"
			requested, found := input.Profile.Aspect(input.State.DesiredAspect)
			if input.Route != nil && !input.RouteBlocksFree {
				decision.Reason = "route_blocks_not_free"
			} else if found && requested.Role == model.SignalRoleProceed {
				decision = BALDecision{Aspect: requested.ID, Reason: "manual_authorization", Synchronized: true}
			}
		case input.Profile.RuleSetID != model.SignalRuleSetBAL3 && input.Profile.RuleSetID != model.SignalRuleSetProtectedBAL4:
			decision.Reason = "unsupported_ruleset"
		default:
			caution, _ := input.Profile.AspectForRole(model.SignalRoleCaution)
			decision = BALDecision{Aspect: caution.ID, Reason: "downstream_restrictive_or_unknown", Synchronized: true}
		}
		base[id] = decision
	}
	result := make(map[string]BALDecision, len(base))
	for id, decision := range base {
		input, valid := normalized[id]
		aspect, _ := input.Profile.Aspect(decision.Aspect)
		if !valid || aspect.Role != model.SignalRoleCaution || (input.Profile.RuleSetID != model.SignalRuleSetBAL3 && input.Profile.RuleSetID != model.SignalRuleSetProtectedBAL4) {
			result[id] = decision
			continue
		}
		if input.Definition.Downstream.Kind == model.SignalDownstreamTerminal {
			decision.Reason = "terminal_stop"
			result[id] = decision
			continue
		}
		nextID := input.Definition.Downstream.SignalID
		next, nextValid := normalized[nextID]
		nextBase := base[nextID]
		nextAspect, _ := next.Profile.Aspect(nextBase.Aspect)
		// A new stop invalidates reliance on an old downstream opening at once.
		if nextValid && next.Available && next.State.Error == nil && next.Occupancy == model.OccupancyFree &&
			(next.Definition.Mode == model.SignalModeManual || nextAspect.Role != model.SignalRoleStop) && usableBALDownstream(next) {
			proceed, _ := input.Profile.AspectForRole(model.SignalRoleProceed)
			decision.Aspect = proceed.ID
			decision.Reason = "downstream_available"
		}
		result[id] = decision
	}
	return result
}

func usableBALDownstream(input BALSignalInput) bool {
	state := input.State
	if !state.Synchronized || state.Error != nil || state.CommandedAspect == nil {
		return false
	}
	desired, valid := input.Profile.Aspect(state.DesiredAspect)
	if !valid || (desired.Role != model.SignalRoleCaution && desired.Role != model.SignalRoleProceed) {
		return false
	}
	if state.ReportedAspect != nil && *state.ReportedAspect != *state.CommandedAspect {
		return false
	}
	aspect, found := input.Profile.Aspect(*state.CommandedAspect)
	return found && (aspect.Role == model.SignalRoleCaution || aspect.Role == model.SignalRoleProceed)
}
