package service

import (
	"context"
	"errors"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/observability"
)

func (s *SignalService) SetMetrics(metrics *observability.Metrics) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.metrics = metrics
	metrics.RegisterWorkerProgress("signal_reconcile", &s.progress, 5*time.Second)
	s.updateSignalMetricsLocked()
}

func (s *SignalService) updateSignalMetricsLocked() {
	unsynchronized, commandUnknown, reportUnknown := 0, 0, 0
	for _, r := range s.entries {
		if !r.state.Synchronized {
			unsynchronized++
		}
		if r.state.CommandedAspect == nil {
			commandUnknown++
		}
		if r.state.ReportedAspect == nil {
			reportUnknown++
		}
	}
	s.metrics.SetSignalStateCounts(unsynchronized, commandUnknown, reportUnknown)
}

func (s *SignalService) dispatch(ctx context.Context, id string, r *signalRuntime, generation uint64, target model.SignalAspectID, restrictive bool) error {
	ctx, finishLog := observability.BeginOperation(ctx, s.logger, "signals", "dispatch")
	started := time.Now()
	kind := "normal"
	s.mu.RLock()
	metrics := s.metrics
	if r.resynchronizing && (r.definition.Mode == model.SignalModeAutomatic || r.stopRequired) {
		kind = "recovery"
	} else if r.state.CommandedAspect != nil && *r.state.CommandedAspect == target {
		kind = "refresh"
	}
	s.mu.RUnlock()
	err := s.dispatchSignal(ctx, id, r, generation, target, restrictive)
	result := "ok"
	switch {
	case errors.Is(err, ErrSafetyPreempted), errors.Is(err, context.Canceled):
		result = "preempted"
	case errors.Is(err, context.DeadlineExceeded):
		result = "timeout"
	case errors.Is(err, ErrSignalUnavailable):
		result = "unavailable"
	case err != nil:
		result = "failed"
	}
	metrics.ObserveSignalCommand(kind, result, time.Since(started))
	finishLog(result)
	return err
}
