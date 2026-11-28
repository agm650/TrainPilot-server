package service

import (
	"context"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station"
)

func (r *RailwayService) DCCEXTurnoutDiagnostics(ctx context.Context, user model.User) (model.DCCEXTurnoutDiagnostics, error) {
	out := model.DCCEXTurnoutDiagnostics{Mode: "unsupported", Bindings: []model.DCCEXTurnoutDiagnostic{}}
	if !Allowed(user.Role, PermissionView) {
		return out, ErrPermissionDenied
	}
	manager, ok := r.station.(declaredTurnoutManager)
	if !ok {
		return out, nil
	}
	out.Mode = "raw"
	if !manager.ManagesDeclaredTurnouts() {
		return out, nil
	}
	out.Mode = "declared"
	out.StationIdentity = r.declaredTurnoutIdentity
	if firmware, ok := r.station.(interface{ DeclaredTurnoutFirmware() string }); ok {
		out.Firmware = firmware.DeclaredTurnoutFirmware()
	}
	if out.StationIdentity == "" {
		out.LastError = "declared turnout installation identity is not configured"
		return out, nil
	}
	bindings, err := r.store.ListDCCEXTurnoutBindings(ctx, out.StationIdentity)
	if err != nil {
		return out, err
	}
	r.declaredTurnoutMu.Lock()
	defer r.declaredTurnoutMu.Unlock()
	if r.declaredTurnoutLastError != nil {
		out.LastError = r.declaredTurnoutLastError.Error()
	}
	provider, hasState := r.station.(station.AccessorySynchronizationProvider)
	for _, b := range bindings {
		entry := model.DCCEXTurnoutDiagnostic{TurnoutID: b.TurnoutID, EndpointID: b.EndpointID, ObjectID: b.ObjectID, LinearAddress: b.LinearAddress, CreatedAddress: b.CreatedAddress, Revision: b.Revision, State: "unprepared"}
		switch {
		case !b.Active:
			entry.State = "retired"
		case r.declaredTurnoutErrors[b.ObjectID] != nil:
			entry.State = "error"
			entry.Reason = r.declaredTurnoutErrors[b.ObjectID].Error()
			entry.ReasonCode = "preparation_failed"
			if classifier, ok := r.station.(interface{ DeclaredTurnoutErrorCode(error) string }); ok {
				entry.ReasonCode = classifier.DeclaredTurnoutErrorCode(r.declaredTurnoutErrors[b.ObjectID])
			}
		case !station.CanQueryBasicAccessories(r.station):
			entry.State = "firmware_unavailable"
			entry.ReasonCode = "unsupported"
			entry.Reason = "declared turnout reads require verified DCC-EX firmware 5.6.6"
		case hasState:
			state := provider.BasicAccessorySynchronization(b.LinearAddress)
			if state.TurnoutID != b.TurnoutID || state.EndpointID != b.EndpointID {
				entry.State = "synchronizing"
			} else if !state.Prepared {
				entry.State = "unprepared"
			} else if state.Ready {
				entry.State = "ready"
			} else {
				entry.State = "initialization_required"
			}
		}
		if b.Active {
			if progress, ok := r.station.(interface{ DeclaredTurnoutPreparation(int) string }); ok {
				if stage := progress.DeclaredTurnoutPreparation(b.LinearAddress); stage != "" {
					entry.State = stage
					entry.ReasonCode, entry.Reason = "", ""
				}
			}
		}
		out.Bindings = append(out.Bindings, entry)
	}
	return out, nil
}
