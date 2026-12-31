package service

import (
	"context"
	"fmt"

	"github.com/agm650/TrainPilot-server/internal/domain"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/persistence/faults"
	"github.com/agm650/TrainPilot-server/internal/station"
)

// A current read view cannot revive persisted observations after disconnect,
// configuration change or a newer native observation queued for persistence.
// Double-check every endpoint to reject mixed compound snapshots.
func (r *RailwayService) overlayDeclaredTurnoutState(turnout *model.Turnout) {
	provider, ok := r.station.(station.AccessorySynchronizationProvider)
	if !ok || len(turnout.Endpoints) == 0 {
		return
	}
	first := provider.BasicAccessorySynchronization(turnout.Endpoints[0].LinearAddress)
	if !first.Managed {
		return
	}
	states := map[string]model.AccessoryPosition{}
	epochs := map[int]station.AccessorySynchronization{}
	valid := true
	for _, endpoint := range turnout.Endpoints {
		state := provider.BasicAccessorySynchronization(endpoint.LinearAddress)
		epochs[endpoint.LinearAddress] = state
		if !state.Managed || !state.Ready || state.TurnoutID != turnout.ID || state.EndpointID != endpoint.ID {
			valid = false
			break
		}
		states[endpoint.ID] = state.Position
	}
	for address, observed := range epochs {
		if provider.BasicAccessorySynchronization(address) != observed {
			valid = false
		}
	}
	position, known := model.ResolveTurnoutPosition(*turnout, states)
	turnout.ReportedPosition = ""
	turnout.ReportedState = "unknown"
	turnout.ReportedStatus = station.AccessoryReportUnknown
	turnout.Quality = station.AccessoryReportStation
	if valid && known {
		turnout.ReportedPosition = position
		turnout.ReportedStatus = station.AccessoryReportKnown
		if turnout.Kind == model.TurnoutKindSimple && (position == "straight" || position == "diverging") {
			turnout.ReportedState = position
		}
	}
}

func (r *RailwayService) validateDeclaredTurnoutBindings(turnout model.Turnout, initialized bool) error {
	provider, ok := r.station.(station.AccessorySynchronizationProvider)
	if !ok {
		return nil
	}
	for _, endpoint := range turnout.Endpoints {
		state := provider.BasicAccessorySynchronization(endpoint.LinearAddress)
		if !state.Managed {
			continue
		}
		if !state.Prepared || state.TurnoutID != turnout.ID || state.EndpointID != endpoint.ID {
			return fmt.Errorf("%w: turnout binding is not prepared for this definition", station.ErrUnsupported)
		}
		if initialized && !state.Ready {
			return station.ErrAccessoryInitializationRequired
		}
	}
	return nil
}

func (r *RailwayService) withDeclaredTurnoutDefinition(ctx context.Context, expected model.Turnout, use func(context.Context) error) error {
	manager, ok := r.station.(declaredTurnoutManager)
	if !ok || !manager.ManagesDeclaredTurnouts() {
		return use(ctx)
	}
	return r.coordinator.WithTurnoutConfiguration(ctx, func(lease context.Context) error {
		current, err := r.store.GetTurnout(lease, expected.ID)
		if err != nil {
			return err
		}
		if !domain.TurnoutCommandDefinitionEqual(current, expected) {
			return fmt.Errorf("%w: turnout definition changed before hardware dispatch", faults.ErrConflict)
		}
		return use(lease)
	})
}
