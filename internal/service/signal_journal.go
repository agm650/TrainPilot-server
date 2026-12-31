package service

import (
	"reflect"

	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/persistence/faults"
	"github.com/agm650/TrainPilot-server/internal/station"
)

const SignalJournalCapacity = 128

func (s *SignalService) Journal(id string) ([]model.SignalJournalEntry, error) {
	s.reloadMu.Lock()
	defer s.reloadMu.Unlock()
	s.mu.RLock()
	defer s.mu.RUnlock()
	r := s.entries[id]
	if r == nil {
		return nil, faults.ErrNotFound
	}
	result := make([]model.SignalJournalEntry, len(r.journal))
	for i, entry := range r.journal {
		entry.State = cloneSignalState(entry.State)
		if entry.AspectCode != nil {
			v := *entry.AspectCode
			entry.AspectCode = &v
		}
		result[i] = entry
	}
	return result, nil
}

func (s *SignalService) recordSignalJournalLocked(r *signalRuntime, e events.Event, kind string, aspect model.SignalAspectID, reason string, commandGeneration uint64) {
	s.recordSignalJournalSnapshotLocked(r, e, kind, aspect, reason, commandGeneration, s.occupancySnapshot())
}

func (s *SignalService) recordSignalJournalSnapshotLocked(r *signalRuntime, e events.Event, kind string, aspect model.SignalAspectID, reason string, commandGeneration uint64, snapshot OccupancySnapshot) {
	occupancy := func(id string) model.OccupancyState {
		v := snapshot.Blocks[id].State
		if v == "" {
			return model.OccupancyUnknown
		}
		return v
	}
	d := r.definition
	down := d.Downstream
	routeID := ""
	if route := s.routeSelectionLocked(r); route != nil {
		routeID = route.RouteID
		if len(d.Routes) > 0 {
			down = route.Downstream
		}
	}
	entry := model.SignalJournalEntry{Sequence: e.Sequence, Timestamp: e.Timestamp, Kind: kind, SignalID: d.ID, RouteID: routeID, ProtectedBlockID: d.ProtectedBlockID, ProtectedOccupancy: occupancy(d.ProtectedBlockID), ContextOccupancyRevision: snapshot.Revision, RuntimeGeneration: r.generation, NetworkGeneration: s.feedbackEpoch.Generation, PowerGeneration: s.feedbackEpoch.PowerGeneration, Connectivity: s.status.Connectivity, TrackPower: s.status.TrackPower, Aspect: aspect, Reason: reason, State: cloneSignalState(r.state)}
	if entry.Connectivity == "" {
		entry.Connectivity = station.Connectivity("unknown")
	}
	if entry.TrackPower == "" {
		entry.TrackPower = "unknown"
	}
	if next := s.entries[down.SignalID]; down.Kind == model.SignalDownstreamSignal && next != nil {
		entry.DownstreamBlockID = next.definition.ProtectedBlockID
		entry.DownstreamOccupancy = occupancy(entry.DownstreamBlockID)
	}
	entry.CommandGeneration = commandGeneration
	entry.LinearAddress = d.Endpoint.LinearAddress
	if code, found := d.Endpoint.AspectCodes[aspect]; found {
		v := code
		entry.AspectCode = &v
	}
	entry.EventSequence = e.Sequence
	entry.Sequence = 1
	if len(r.journal) > 0 {
		last := r.journal[len(r.journal)-1]
		entry.Sequence = last.Sequence + 1
		if kind == "context" {
			last.Sequence = entry.Sequence
			last.EventSequence = entry.EventSequence
			last.Timestamp = entry.Timestamp
			last.Kind = entry.Kind
			last.CommandGeneration = entry.CommandGeneration
			if reflect.DeepEqual(last, entry) {
				return
			}
		}
	}
	if len(r.journal) == SignalJournalCapacity {
		copy(r.journal, r.journal[1:])
		r.journal[len(r.journal)-1] = entry
	} else {
		r.journal = append(r.journal, entry)
	}
}

func (s *SignalService) publishSignalCommandedLocked(r *signalRuntime, target model.SignalAspectID) {
	e := s.events.Publish(events.SignalCommanded, model.SignalCommanded{SignalID: r.definition.ID, Aspect: target})
	reason := r.state.InhibitedReason
	if r.definition.Mode == model.SignalModeManual && target != r.definition.FallbackAspect {
		reason = "manual_command"
	}
	s.recordSignalJournalLocked(r, e, "commanded", target, reason, r.generation)
}

func (s *SignalService) publishSignalFailedLocked(r *signalRuntime, target model.SignalAspectID, reason string, commandGeneration uint64) {
	e := s.events.Publish(events.SignalCommandFailed, model.SignalCommandFailed{SignalID: r.definition.ID, Aspect: target, Reason: reason})
	s.recordSignalJournalLocked(r, e, "command_failed", target, reason, commandGeneration)
}
