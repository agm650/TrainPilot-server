package model

import "slices"

// HasRouteConflict mirrors the atomic persistence predicate. Definitions are
// keyed by their canonical IDs; absent/idle routes do not hold resources.
// Sharing a turnout conflicts even when both routes request the same position.
func HasRouteConflict(route RouteDefinition, definitions map[string]RouteDefinition, states map[string]Route) bool {
	for id, other := range definitions {
		if id == route.ID || states[id].State != "active" && states[id].State != "reserved" {
			continue
		}
		if slices.Contains(route.ConflictRouteIDs, id) || slices.Contains(other.ConflictRouteIDs, route.ID) {
			return true
		}
		for _, block := range route.BlockIDs {
			if slices.Contains(other.BlockIDs, block) {
				return true
			}
		}
		for turnout := range route.TurnoutStates {
			if _, shared := other.TurnoutStates[turnout]; shared {
				return true
			}
		}
	}
	return false
}
