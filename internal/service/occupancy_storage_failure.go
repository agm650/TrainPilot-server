package service

import "github.com/agm650/TrainPilot-server/internal/model"

// A failed configuration read cannot validate cached free observations.
// Invalidation requires no database access and publishes only restrictive
// changes. Recovery requires fresh observations, even for sticky sources.
func (s *OccupancyService) invalidateStorageObservations() {
	now := s.clock.Now().UTC()
	s.mu.Lock()
	if len(s.observations) > 0 {
		s.revision++
	}
	clear(s.observations)
	clear(s.diagnostics)
	var changes []model.BlockOccupancy
	for id, state := range s.states {
		unknown := model.NewUnknownBlockOccupancy(id, now)
		if state.State != model.OccupancyUnknown || state.Occupant != nil {
			s.states[id] = unknown
			s.revision++
			changes = append(changes, unknown)
		}
	}
	s.updateMetricsLocked(nil, now)
	s.mu.Unlock()
	for i := range changes {
		s.publish(&changes[i])
	}
}
