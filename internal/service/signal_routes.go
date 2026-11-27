package service

import (
	"context"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/store"
)

type SignalRouteSelection struct {
	RouteID    string
	Downstream model.SignalDownstream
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
		selection = SignalRouteSelection{RouteID: binding.RouteID, Downstream: binding.Downstream}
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
	needed := false
	for _, r := range s.entries {
		needed = needed || len(r.definition.Routes) > 0
	}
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
	if len(r.definition.Routes) == 0 {
		return nil
	}
	selection := SelectSignalRoute(r.definition, s.routing)
	if s.routingUnavailable {
		selection.Reason = "route_unavailable"
	}
	return &selection
}
