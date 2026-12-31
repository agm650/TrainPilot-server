package service

import (
	"context"
	"reflect"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/observability"
	"github.com/agm650/TrainPilot-server/internal/station"
)

// Optional management contract: neither CommandStation nor turnout geometry
// depends on a particular object's native protocol.
type declaredTurnoutManager interface {
	ManagesDeclaredTurnouts() bool
	ListTurnoutObjectIDs(context.Context) ([]int, error)
	SetTurnoutBindings([]model.DCCEXTurnoutBinding) error
	PrepareTurnoutBinding(context.Context, model.DCCEXTurnoutBinding) (bool, error)
}

// ConfigureDCCEXTurnouts must run before StartFeedback. Configuration validation
// requires this deployment-local identity; the store validates it again.
func (r *RailwayService) ConfigureDCCEXTurnouts(identity string) error {
	return r.ConfigureDCCEXTurnoutsContext(context.Background(), identity)
}

func (r *RailwayService) ConfigureDCCEXTurnoutsContext(ctx context.Context, identity string) error {
	manager, ok := r.station.(declaredTurnoutManager)
	if !ok || !manager.ManagesDeclaredTurnouts() {
		return station.ErrUnsupported
	}
	if _, err := r.store.ListDCCEXTurnoutBindings(ctx, identity); err != nil {
		return err
	}
	r.declaredTurnoutIdentity = identity
	return nil
}

func (r *RailwayService) runDeclaredTurnouts(ctx context.Context) {
	manager, ok := r.station.(declaredTurnoutManager)
	provider, hasEpochs := r.station.(station.FeedbackStateProvider)
	if !ok || !hasEpochs || r.declaredTurnoutIdentity == "" {
		return
	}
	var epoch station.FeedbackState
	var previous []model.DCCEXTurnoutBinding
	var inventory []int
	completed := map[int]bool{}
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		current := provider.FeedbackState()
		if current.Available && station.CanQueryBasicAccessories(r.station) {
			if current.Generation != epoch.Generation || current.PowerGeneration != epoch.PowerGeneration {
				previous = nil
				completed = map[int]bool{}
				inventory = nil
				ids, err := manager.ListTurnoutObjectIDs(ctx)
				if err == nil {
					inventory = ids
					epoch = current
				} else {
					r.recordDeclaredTurnoutError(err)
					goto wait
				}
			}
			bindings, err := r.store.SyncDCCEXTurnoutBindings(ctx, r.declaredTurnoutIdentity, inventory)
			if err != nil {
				r.recordDeclaredTurnoutError(err)
				goto wait
			}
			desired := append([]model.DCCEXTurnoutBinding{}, bindings...)
			for i := range desired {
				desired[i].CreatedAddress = 0
			}
			if !reflect.DeepEqual(desired, previous) {
				if err := manager.SetTurnoutBindings(bindings); err != nil {
					r.recordDeclaredTurnoutError(err)
					goto wait
				}
				if err := r.invalidateDeclaredTurnoutBindings(ctx, bindings); err != nil {
					r.recordDeclaredTurnoutError(err)
					goto wait
				}
				r.declaredTurnoutMu.Lock()
				r.declaredTurnoutErrors = map[int]error{}
				r.declaredTurnoutMu.Unlock()
				previous = desired
				completed = map[int]bool{}
			}
			for _, binding := range bindings {
				if synchronization, ok := r.station.(station.AccessorySynchronizationProvider); ok {
					state := synchronization.BasicAccessorySynchronization(binding.LinearAddress)
					if state.Managed && !state.Prepared {
						delete(completed, binding.ObjectID)
					}
				}
				if completed[binding.ObjectID] {
					continue
				}
				operationCtx, finishLog := observability.BeginOperation(ctx, r.logger, "station", "declared_turnout_prepare")
				started := time.Now()
				err := r.coordinator.WithTurnoutConfiguration(operationCtx, func(lease context.Context) error {
					if err := r.store.ValidateCurrentDCCEXTurnoutBinding(lease, binding); err != nil {
						return err
					}
					changed, err := manager.PrepareTurnoutBinding(lease, binding)
					if err != nil {
						return err
					}
					if changed {
						return r.store.ConfirmDCCEXTurnoutDeclaration(lease, binding)
					}
					return nil
				})
				r.metrics.ObserveStationCommand("declared_turnout_prepare", err, time.Since(started))
				finishLog(metricResult(err))
				r.recordDeclaredBindingResult(binding, err)
				if err == nil {
					completed[binding.ObjectID] = true
				}
				state := provider.FeedbackState()
				if ctx.Err() != nil || !state.Available || state.Generation != epoch.Generation || state.PowerGeneration != epoch.PowerGeneration {
					break
				}
			}
			if len(completed) == len(bindings) {
				r.recordDeclaredTurnoutError(nil)
			}
		}
	wait:
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (r *RailwayService) recordDeclaredTurnoutError(err error) {
	r.declaredTurnoutMu.Lock()
	old := r.declaredTurnoutLastError
	r.declaredTurnoutLastError = err
	r.declaredTurnoutMu.Unlock()
	if err != nil && r.feedbackLogger != nil && (old == nil || old.Error() != err.Error()) {
		r.feedbackLogger.Info("station.turnout.reconciliation", "result", "error", "error", err)
	}
}

func (r *RailwayService) invalidateDeclaredTurnoutBindings(ctx context.Context, bindings []model.DCCEXTurnoutBinding) error {
	seen := map[string]bool{}
	for _, b := range bindings {
		if seen[b.TurnoutID] {
			continue
		}
		seen[b.TurnoutID] = true
		r.accessoryMu.Lock()
		r.accessories.invalidate(b.TurnoutID)
		if runtime := r.turnoutRuntime[b.TurnoutID]; runtime != nil {
			runtime.generation++
			r.signalTurnoutUpdateLocked(b.TurnoutID)
		}
		r.accessoryMu.Unlock()
		if err := r.persistTurnoutObservation(ctx, b.TurnoutID, "", station.AccessoryReportUnknown, station.AccessoryReportStation); err != nil {
			return err
		}
	}
	return nil
}

func (r *RailwayService) recordDeclaredBindingResult(binding model.DCCEXTurnoutBinding, err error) {
	r.declaredTurnoutMu.Lock()
	if r.declaredTurnoutErrors == nil {
		r.declaredTurnoutErrors = map[int]error{}
	}
	old, seen := r.declaredTurnoutErrors[binding.ObjectID]
	r.declaredTurnoutErrors[binding.ObjectID] = err
	if err != nil {
		r.declaredTurnoutLastError = err
	}
	r.declaredTurnoutMu.Unlock()
	if r.feedbackLogger == nil || (seen && ((old == nil && err == nil) || (old != nil && err != nil && old.Error() == err.Error()))) {
		return
	}
	result := "prepared"
	level := "ready_for_initialization"
	if err != nil {
		result, level = "error", "preparation_failed"
		if classifier, ok := r.station.(interface{ DeclaredTurnoutErrorCode(error) string }); ok {
			level = classifier.DeclaredTurnoutErrorCode(err)
		}
	}
	if level == "superseded" {
		result = "discarded"
	}
	r.feedbackLogger.Info("station.turnout.reconciliation", "object_id", binding.ObjectID, "turnout_id", binding.TurnoutID, "endpoint_id", binding.EndpointID, "address", binding.LinearAddress, "result", result, "reason_code", level, "error", err)
}
