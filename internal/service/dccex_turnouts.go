package service

import (
	"context"
	"fmt"
	"reflect"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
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
	manager, ok := r.station.(declaredTurnoutManager)
	if !ok || !manager.ManagesDeclaredTurnouts() {
		return station.ErrUnsupported
	}
	if _, err := r.store.ListDCCEXTurnoutBindings(context.Background(), identity); err != nil {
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
				err := r.store.WithCurrentDCCEXTurnoutBinding(ctx, binding, func(lease context.Context) error {
					changed, err := manager.PrepareTurnoutBinding(lease, binding)
					if err != nil {
						return err
					}
					if changed {
						return r.store.ConfirmDCCEXTurnoutDeclaration(lease, binding)
					}
					return nil
				})
				if err != nil {
					r.recordDeclaredTurnoutError(fmt.Errorf("object %d: %w", binding.ObjectID, err))
				} else {
					completed[binding.ObjectID] = true
				}
				state := provider.FeedbackState()
				if ctx.Err() != nil || !state.Available || state.Generation != epoch.Generation || state.PowerGeneration != epoch.PowerGeneration {
					break
				}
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
	r.declaredTurnoutLastError = err
	r.declaredTurnoutMu.Unlock()
}

func (r *RailwayService) invalidateDeclaredTurnoutBindings(ctx context.Context, bindings []model.DCCEXTurnoutBinding) error {
	seen := map[string]bool{}
	for _, b := range bindings {
		if seen[b.TurnoutID] {
			continue
		}
		seen[b.TurnoutID] = true
		r.accessoryMu.Lock()
		delete(r.accessoryStates, b.TurnoutID)
		delete(r.accessoryReports, b.TurnoutID)
		delete(r.accessoryQualities, b.TurnoutID)
		delete(r.accessoryGenerations, b.TurnoutID)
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
