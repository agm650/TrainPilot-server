package service

import (
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station"
	"time"
)

// turnoutObservations owns endpoint observations and their interpretation.
// Callers serialize it with RailwayService.accessoryMu. It does not access
// persistence, clocks, goroutines or station transports.
type turnoutObservations struct {
	endpoints map[string]map[string]accessoryEndpointState
}

type accessoryObservationFence struct {
	valid        bool
	startedAt    time.Time
	confirmation uint64
}

func (o *turnoutObservations) ensure(id string) {
	if o.endpoints == nil {
		o.endpoints = map[string]map[string]accessoryEndpointState{}
	}
	if o.endpoints[id] == nil {
		o.endpoints[id] = map[string]accessoryEndpointState{}
	}
}

func (o *turnoutObservations) observe(id, endpoint string, event station.AccessoryStateEvent, fence accessoryObservationFence) bool {
	o.ensure(id)
	state := o.endpoints[id][endpoint]
	if event.HasKnownPosition() {
		state.position = event.Position
		state.report = station.AccessoryReportKnown
	} else if event.State.Valid() {
		state.position = ""
		state.report = event.State
	} else {
		return false
	}
	if event.Quality.Valid() {
		state.quality = event.Quality
	}
	if fence.valid && (event.ObservedAt.IsZero() || !event.ObservedAt.Before(fence.startedAt)) {
		state.confirmation = fence.confirmation
	}
	o.endpoints[id][endpoint] = state
	return true
}

func (o *turnoutObservations) seed(turnout model.Turnout) {
	position, ok := turnout.Position(turnout.ReportedPosition)
	if !ok {
		return
	}
	o.ensure(turnout.ID)
	for _, endpoint := range turnout.Endpoints {
		if _, exists := o.endpoints[turnout.ID][endpoint.ID]; exists {
			continue
		}
		quality := turnout.Quality
		if !quality.Valid() {
			quality = station.AccessoryReportAssumed
		}
		o.endpoints[turnout.ID][endpoint.ID] = accessoryEndpointState{position: model.PhysicalAccessoryPosition(endpoint, position.Endpoints[endpoint.ID]), report: station.AccessoryReportKnown, quality: quality}
	}
}

func (o *turnoutObservations) invalidate(id string) { delete(o.endpoints, id) }

func (o *turnoutObservations) confirmed(id string, changed map[string]bool, confirmation uint64) bool {
	for endpoint := range changed {
		if o.endpoints[id][endpoint].confirmation != confirmation {
			return false
		}
	}
	return true
}

func (o *turnoutObservations) resolve(turnout model.Turnout) (string, station.AccessoryReportState, station.AccessoryReportQuality) {
	endpoints := o.endpoints[turnout.ID]
	states := make(map[string]model.AccessoryPosition, len(turnout.Endpoints))
	quality := station.AccessoryReportPhysical
	for _, endpoint := range turnout.Endpoints {
		state, exists := endpoints[endpoint.ID]
		if !exists || state.report == station.AccessoryReportUnknown {
			return "", station.AccessoryReportUnknown, aggregateAccessoryQuality(quality, state.quality)
		}
		if state.report == station.AccessoryReportInvalid {
			return "", station.AccessoryReportInvalid, aggregateAccessoryQuality(quality, state.quality)
		}
		if !state.position.Valid() {
			return "", station.AccessoryReportUnknown, aggregateAccessoryQuality(quality, state.quality)
		}
		states[endpoint.ID] = state.position
		quality = aggregateAccessoryQuality(quality, state.quality)
	}
	position, ok := model.ResolveTurnoutPosition(turnout, states)
	if !ok {
		return "", station.AccessoryReportInvalid, quality
	}
	return position, station.AccessoryReportKnown, quality
}

func aggregateAccessoryQuality(current, next station.AccessoryReportQuality) station.AccessoryReportQuality {
	if !next.Valid() {
		return station.AccessoryReportAssumed
	}
	rank := func(quality station.AccessoryReportQuality) int {
		switch quality {
		case station.AccessoryReportPhysical:
			return 3
		case station.AccessoryReportStation:
			return 2
		default:
			return 1
		}
	}
	if rank(next) < rank(current) {
		return next
	}
	return current
}
