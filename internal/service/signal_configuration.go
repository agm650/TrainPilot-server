package service

import (
	"context"
	"errors"
	"fmt"
	"maps"

	"github.com/agm650/TrainPilot-server/internal/model"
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
	err = station.SendExtendedAccessory(ctx, s.station, station.ExtendedAccessoryCommand{Address: d.Endpoint.LinearAddress, Aspect: code})
	if err != nil {
		s.events.Publish("signal.command.failed", model.SignalCommandFailed{SignalID: d.ID, Aspect: d.FallbackAspect, Reason: "command_failed"})
		return fmt.Errorf("%w: could not dispatch the old endpoint's stop aspect", ErrSignalUnavailable)
	}
	s.events.Publish("signal.commanded", model.SignalCommanded{SignalID: d.ID, Aspect: d.FallbackAspect})
	return nil
}
