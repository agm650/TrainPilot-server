package service

import (
	"context"
	"sort"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/store"
)

func sortedSignalKeys[V any](values map[string]V) []string {
	ids := make([]string, 0, len(values))
	for id := range values {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

type SignalRouteSelection struct {
	RouteID    string
	Downstream model.SignalDownstream
	Indication model.SignalAspectID
	Reason     string
}

// An established path is unique at this signal, conflict-free and has usable
// observed turnout positions. Occupancy remains a separate BAL input so an
// unknown next block retains WARNING, as for fixed downstream signals.
func SelectSignalRoute(d model.SignalDefinition, snapshot store.SignalRoutingSnapshot) SignalRouteSelection {
	selection := SignalRouteSelection{Reason: "route_not_established"}
	for _, binding := range d.Routes {
		if snapshot.Routes[binding.RouteID].State != "active" {
			continue
		}
		if selection.RouteID != "" {
			return SignalRouteSelection{Reason: "route_ambiguous"}
		}
		selection = SignalRouteSelection{RouteID: binding.RouteID, Downstream: binding.Downstream, Indication: binding.Indication}
	}
	if selection.RouteID == "" {
		return selection
	}
	route, found := snapshot.Definitions[selection.RouteID]
	if !found {
		selection.Reason = "route_unavailable"
		return selection
	}
	for id, other := range snapshot.Definitions {
		if id == route.ID || snapshot.Routes[id].State != "active" && snapshot.Routes[id].State != "reserved" {
			continue
		}
		conflict := containsID(route.ConflictRouteIDs, id) || containsID(other.ConflictRouteIDs, route.ID)
		for _, block := range route.BlockIDs {
			conflict = conflict || containsID(other.BlockIDs, block)
		}
		for turnout := range route.TurnoutStates {
			_, shared := other.TurnoutStates[turnout]
			conflict = conflict || shared
		}
		if conflict {
			selection.Reason = "route_conflict"
			return selection
		}
	}
	for id, position := range route.TurnoutStates {
		t, found := snapshot.Turnouts[id]
		if !found || t.Pending || t.ReportedStatus != station.AccessoryReportKnown || !t.Quality.Valid() || t.CommandStatus != model.TurnoutCommandSucceeded || t.DesiredPosition != position || t.ReportedPosition != position {
			selection.Reason = "route_turnout_unconfirmed"
			return selection
		}
	}
	return selection
}

func containsID(ids []string, id string) bool {
	for _, v := range ids {
		if v == id {
			return true
		}
	}
	return false
}

func (s *SignalService) refreshSignalRouting(ctx context.Context) error {
	s.routingReadMu.Lock()
	defer s.routingReadMu.Unlock()
	s.mu.RLock()
	needed := len(s.entries) > 0
	s.mu.RUnlock()
	if !needed {
		return nil
	}
	snapshot, err := s.store.SignalRoutingSnapshot(ctx)
	s.mu.Lock()
	s.routing = snapshot
	s.routingUnavailable = err != nil
	s.mu.Unlock()
	return err
}

func (s *SignalService) routeSelectionLocked(r *signalRuntime) *SignalRouteSelection {
	if s.initializingBlocks[r.definition.ProtectedBlockID] > 0 {
		return &SignalRouteSelection{Reason: "turnout_initialization"}
	}
	if len(r.definition.Routes) == 0 {
		for _, id := range sortedSignalKeys(s.routing.Definitions) {
			d := s.routing.Definitions[id]
			state := s.routing.Routes[id].State
			if (state == "reserved" || state == "active") && containsID(d.BlockIDs, r.definition.ProtectedBlockID) {
				if state != "active" || !s.routeDirections[id][r.definition.Placement] {
					return &SignalRouteSelection{RouteID: id, Reason: "route_protected"}
				}
				// A fixed intermediate signal keeps its explicit downstream. It
				// must still respect the established route's direction and locks.
				guard := r.definition
				guard.Routes = []model.SignalRouteBinding{{RouteID: id, Downstream: guard.Downstream}}
				selection := SelectSignalRoute(guard, s.routing)
				if selection.Reason == "" {
					selection.Reason = s.routeFreshReasonLocked(id)
				}
				return &selection
			}
		}
		if s.routingUnavailable {
			return &SignalRouteSelection{Reason: "route_unavailable"}
		}
		return nil
	}
	selection := SelectSignalRoute(r.definition, s.routing)
	if selection.Reason == "" && !s.routeDirections[selection.RouteID][r.definition.Placement] {
		selection.Reason = "route_direction_unavailable"
	}
	if selection.Reason == "" {
		selection.Reason = s.routeFreshReasonLocked(selection.RouteID)
	}
	if s.routingUnavailable {
		selection.Reason = "route_unavailable"
	}
	return &selection
}

func (s *SignalService) routeOpeningAllowedLocked(r *signalRuntime) bool {
	selection := s.routeSelectionLocked(r)
	if selection != nil && selection.Reason != "" {
		return false
	}
	if r.profile.RuleSetID == model.SignalRuleSetDirection3 {
		return selection != nil && selection.RouteID != ""
	}
	if r.profile.RuleSetID == model.SignalRuleSetProtectedBAL4 {
		return s.routeProtectionFreeLocked(r, selection, s.occupancySnapshot())
	}
	if r.profile.RuleSetID == model.SignalRuleSetDeclarative && selection != nil {
		return s.routeProtectionFreeLocked(r, selection, s.occupancySnapshot())
	}
	return r.profile.RuleSetID != model.SignalRuleSetShunting2 || s.routeBlocksFreeLocked(selection, s.occupancySnapshot())
}

// The protected block is handled by BAL (S when occupied). Other turnout
// zones on the path must be known free before C can be lifted.
func (s *SignalService) routeProtectionFreeLocked(r *signalRuntime, selection *SignalRouteSelection, snapshot OccupancySnapshot) bool {
	if selection == nil || selection.RouteID == "" {
		return false
	}
	route, found := s.routing.Definitions[selection.RouteID]
	if !found || !s.routeTurnoutZonesMappedLocked(route) {
		return false
	}
	for _, id := range route.BlockIDs {
		if id != r.definition.ProtectedBlockID && s.turnoutBlocks[id] && snapshot.Blocks[id].State != model.OccupancyFree {
			return false
		}
	}
	return true
}

func (s *SignalService) routeTurnoutZonesMappedLocked(route model.RouteDefinition) bool {
	for id := range route.TurnoutStates {
		owner := s.turnoutBlockIDs[id]
		if owner == "" || !containsID(route.BlockIDs, owner) {
			return false
		}
	}
	return true
}

// Shunting protects every zone of its selected path, not only the first block.
func (s *SignalService) routeBlocksFreeLocked(selection *SignalRouteSelection, snapshot OccupancySnapshot) bool {
	if selection == nil {
		return true // Standalone manual signal; its protected block is checked separately.
	}
	route, found := s.routing.Definitions[selection.RouteID]
	if !found || len(route.BlockIDs) == 0 || !s.routeTurnoutZonesMappedLocked(route) {
		return false
	}
	for _, id := range route.BlockIDs {
		if snapshot.Blocks[id].State != model.OccupancyFree {
			return false
		}
	}
	return true
}

// Lock ordering: routingReadMu -> store routing lease -> signal mu. All
// database reads finish before the callback can send a station command.
func (s *SignalService) withFreshRouting(ctx context.Context, use func(context.Context) error) error {
	s.routingReadMu.Lock()
	locked := true
	defer func() {
		if locked {
			s.routingReadMu.Unlock()
		}
	}()
	return s.store.WithSignalRoutingSnapshot(ctx, func(writeCtx context.Context, snapshot store.SignalRoutingSnapshot) error {
		s.mu.Lock()
		s.routing = snapshot
		s.routingUnavailable = false
		s.mu.Unlock()
		s.routingReadMu.Unlock()
		locked = false
		return use(writeCtx)
	})
}
