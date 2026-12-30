package service

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/observability"
	"github.com/agm650/TrainPilot-server/internal/station"
)

// ApplySignalConfiguration serializes CRUD with imports and runtime reloads.
// A removed/readdressed/remapped endpoint receives its OLD stop command before
// its configuration can disappear. It is never abandoned after a failed stop.
// Metadata-only operations use the same restrictive configuration boundary.
func (s *SignalService) ApplySignalConfiguration(ctx context.Context, id string, next *model.SignalDefinition, apply func() error) error {
	s.reloadMu.Lock()
	defer s.reloadMu.Unlock()
	var retiring *model.SignalDefinition
	if id != "" {
		s.mu.RLock()
		if old := s.entries[id]; old != nil {
			copy := old.definition
			retiring = &copy
		}
		s.mu.RUnlock()
		if retiring != nil && next != nil {
			profiles, err := s.store.ListSignalDecoderProfiles(ctx)
			if err != nil {
				return err
			}
			resolved, err := model.ResolveSignalDecoderProfile(*next, profiles)
			if err != nil {
				return err
			}
			a, b := retiring.Endpoint, resolved.Endpoint
			if a.Kind == b.Kind && a.LinearAddress == b.LinearAddress && maps.Equal(a.AspectCodes, b.AspectCodes) {
				retiring = nil
			}
		}
	}
	if retiring != nil {
		s.Invalidate("configuration_unavailable")
		if err := s.retireSignalEndpoint(ctx, *retiring); err != nil {
			reloadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), signalCommandTimeout)
			defer cancel()
			return errors.Join(err, s.reloadLocked(reloadCtx))
		}
	}
	return s.applyLayoutLocked(ctx, apply)
}

func (s *SignalService) retireSignalEndpoint(ctx context.Context, d model.SignalDefinition) error {
	ctx, cancel := context.WithTimeout(ctx, signalCommandTimeout)
	defer cancel()
	release, err := s.gate.acquirePriority(ctx, commandSignalStop, cancel)
	if err != nil {
		return err
	}
	defer release()
	s.mu.RLock()
	usable := signalPowerUsable(s.status)
	s.mu.RUnlock()
	if p, ok := s.station.(station.HealthProvider); ok && p.Health().Connectivity != station.Online {
		usable = false
	}
	if !usable {
		return ErrSignalUnavailable
	}
	code, ok := d.Endpoint.AspectCodes[d.FallbackAspect]
	if !ok {
		return ErrSignalUnavailable
	}
	_, finishLog := observability.BeginOperation(ctx, s.logger, "station", "retire_signal_endpoint")
	started := time.Now()
	err = station.SendExtendedAccessory(ctx, s.station, station.ExtendedAccessoryCommand{Address: d.Endpoint.LinearAddress, Aspect: code})
	finishLog(metricResult(err))
	s.mu.Lock()
	s.metrics.ObserveStationCommand("extended_accessory", err, time.Since(started))
	result := "ok"
	if err != nil {
		result = "failed"
	}
	s.metrics.ObserveSignalCommand("recovery", result, time.Since(started))
	if r := s.entries[d.ID]; r != nil {
		if err == nil {
			s.publishSignalCommandedLocked(r, d.FallbackAspect)
		} else {
			s.publishSignalFailedLocked(r, d.FallbackAspect, "command_failed", r.generation)
		}
	}
	s.mu.Unlock()
	if err != nil {
		return fmt.Errorf("%w: could not dispatch the old endpoint's stop aspect", ErrSignalUnavailable)
	}
	return nil
}

// Plan under the runtime configuration lock. The preflight has no hardware
// side effects; every retired endpoint receives its previous fallback before
// the import transaction is allowed to remove or replace its definition.
func (s *SignalService) ApplyLayoutWithRetirements(ctx context.Context, prepare func() ([]model.SignalDefinition, error), apply func() error) error {
	s.reloadMu.Lock()
	defer s.reloadMu.Unlock()
	retiring, err := prepare()
	if err != nil {
		return err
	}
	if len(retiring) > 0 {
		s.Invalidate("configuration_unavailable")
		for _, d := range retiring {
			if err := s.retireSignalEndpoint(ctx, d); err != nil {
				reloadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), signalCommandTimeout)
				defer cancel()
				return errors.Join(err, s.reloadLocked(reloadCtx))
			}
		}
	}
	return s.applyLayoutLocked(ctx, apply)
}
