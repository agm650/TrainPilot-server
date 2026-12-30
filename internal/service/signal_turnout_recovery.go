package service

import (
	"context"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station"
)

func (s *SignalService) resetRouteObservationsLocked() {
	s.turnoutEpoch++
	if s.turnoutProbeCancel != nil {
		s.turnoutProbeCancel()
		s.turnoutProbeCancel = nil
	}
	s.turnoutProbeRunning = false
	s.freshTurnouts = map[string]string{}
	s.freshTurnoutSynchronization = map[string]map[int]station.AccessorySynchronization{}
	s.turnoutRetryAt = map[string]time.Time{}
}

func (s *SignalService) routeFreshReasonLocked(routeID string) string {
	route := s.routing.Definitions[routeID]
	for id, position := range route.TurnoutStates {
		if s.freshTurnouts[id] != position || !s.turnoutObservationCurrentLocked(id) {
			if !station.CanQueryBasicAccessories(s.station) {
				return "route_turnout_refresh_unsupported"
			}
			return "route_turnout_resynchronizing"
		}
	}
	return ""
}

// Read-only probes run outside the command worker so a missing turnout reply
// cannot delay a signal STOP. Every endpoint in a compound turnout must answer
// within the same recovery epoch before its route can reopen.
func (s *SignalService) startTurnoutProbeLocked() {
	query, ok := s.station.(station.BasicAccessoryStateQuerier)
	if !ok || !station.CanQueryBasicAccessories(s.station) || s.turnoutProbeRunning || !s.usableLocked() || s.ctx.Err() != nil {
		return
	}
	for _, rid := range sortedSignalKeys(s.routing.Definitions) {
		route := s.routing.Definitions[rid]
		if s.routing.Routes[rid].State != "active" {
			continue
		}
		for _, id := range sortedSignalKeys(route.TurnoutStates) {
			observed := s.routing.Turnouts[id]
			if s.freshTurnouts[id] != "" && s.freshTurnouts[id] == observed.ReportedPosition && s.turnoutObservationCurrentLocked(id) {
				continue
			}
			if s.businessNow().Before(s.turnoutRetryAt[id]) {
				continue
			}
			definition, exists := s.turnoutDefinitions[id]
			if !exists {
				continue
			}
			ctx, cancel := context.WithTimeout(s.ctx, signalCommandTimeout)
			s.turnoutProbeCancel = cancel
			s.turnoutProbeRunning = true
			epoch := s.turnoutEpoch
			s.wg.Add(1)
			go func() {
				defer s.wg.Done()
				defer cancel()
				positions := map[string]model.AccessoryPosition{}
				synchronization := map[int]station.AccessorySynchronization{}
				provider, hasEpochs := s.station.(station.AccessorySynchronizationProvider)
				for _, endpoint := range definition.Endpoints {
					before := station.AccessorySynchronization{}
					if hasEpochs {
						before = provider.BasicAccessorySynchronization(endpoint.LinearAddress)
						if before.Managed && (!before.Ready || before.TurnoutID != definition.ID || before.EndpointID != endpoint.ID) {
							break
						}
					}
					event, err := query.QueryBasicAccessory(ctx, endpoint.LinearAddress)
					if err != nil || ctx.Err() != nil || event.Address != endpoint.LinearAddress || !event.HasKnownPosition() || !event.Quality.Valid() || event.ObservedAt.IsZero() {
						break
					}
					if hasEpochs && before.Managed {
						after := provider.BasicAccessorySynchronization(endpoint.LinearAddress)
						if after != before || !after.Ready {
							break
						}
						synchronization[endpoint.LinearAddress] = after
					}
					positions[endpoint.ID] = event.Position
				}
				position, known := model.ResolveTurnoutPosition(definition, positions)
				for address, observed := range synchronization {
					if provider.BasicAccessorySynchronization(address) != observed {
						known = false
					}
				}
				s.mu.Lock()
				if epoch == s.turnoutEpoch {
					s.turnoutProbeRunning = false
					s.turnoutProbeCancel = nil
					if known && ctx.Err() == nil && s.usableLocked() {
						s.freshTurnouts[id] = position
						if s.freshTurnoutSynchronization == nil {
							s.freshTurnoutSynchronization = map[string]map[int]station.AccessorySynchronization{}
						}
						s.freshTurnoutSynchronization[id] = synchronization
					}
					s.turnoutRetryAt[id] = s.businessNow().Add(500 * time.Millisecond)
				}
				s.mu.Unlock()
				s.notify()
			}()
			return
		}
	}
}

// Cached query rounds are valid only while every queried output keeps its
// initialization and observation token. This check also runs on final dispatch.
func (s *SignalService) turnoutObservationCurrentLocked(id string) bool {
	provider, ok := s.station.(station.AccessorySynchronizationProvider)
	if !ok {
		return true
	}
	definition, exists := s.turnoutDefinitions[id]
	if !exists {
		return false
	}
	for _, endpoint := range definition.Endpoints {
		current := provider.BasicAccessorySynchronization(endpoint.LinearAddress)
		if current.Managed && (!current.Ready || current.TurnoutID != id || current.EndpointID != endpoint.ID || s.freshTurnoutSynchronization[id][endpoint.LinearAddress] != current) {
			return false
		}
	}
	return true
}
