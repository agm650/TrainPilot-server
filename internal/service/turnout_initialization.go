package service

import (
	"context"
	"errors"
	"fmt"
	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/observability"
	"github.com/agm650/TrainPilot-server/internal/station"
	"time"
)

func (r *RailwayService) SetSignalService(s *SignalService) { r.turnoutSignals = s }

func (s *SignalService) beginTurnoutInitialization(ctx context.Context, blocks []string) (func(), error) {
	s.mu.Lock()
	if s.initializingBlocks == nil {
		s.initializingBlocks = map[string]int{}
	}
	for _, id := range blocks {
		s.initializingBlocks[id]++
	}
	for _, entry := range s.entries {
		if s.initializingBlocks[entry.definition.ProtectedBlockID] > 0 {
			s.invalidateLocked(entry, "turnout_initialization")
		}
	}
	s.mu.Unlock()
	s.notify()
	release := func() {
		s.mu.Lock()
		for _, id := range blocks {
			s.initializingBlocks[id]--
		}
		s.mu.Unlock()
		s.notify()
	}
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		ready := true
		s.mu.RLock()
		for _, entry := range s.entries {
			if s.initializingBlocks[entry.definition.ProtectedBlockID] > 0 && (entry.state.CommandedAspect == nil || *entry.state.CommandedAspect != entry.definition.FallbackAspect || entry.state.Pending) {
				ready = false
			}
		}
		s.mu.RUnlock()
		if ready {
			return release, nil
		}
		select {
		case <-ctx.Done():
			release()
			return nil, ctx.Err()
		case <-ticker.C:
		}
	}
}

func initializationPlan(t model.Turnout, target string) ([]model.TurnoutInitializationStep, error) {
	if _, ok := t.Position(target); !ok {
		return nil, ErrInvalidTurnoutPosition
	}
	steps := append([]model.TurnoutInitializationStep{}, t.InitializationSequence...)
	from := t.ReportedPosition
	if len(steps) > 0 {
		from = t.InitializationAnchor()
	} else if from == "" && len(t.Endpoints) > 1 {
		return nil, ErrUnsafeTurnoutTransition
	}
	if len(t.Endpoints) == 1 {
		p, _ := t.Position(target)
		return []model.TurnoutInitializationStep{{EndpointID: t.Endpoints[0].ID, Position: p.Endpoints[t.Endpoints[0].ID]}}, nil
	}
	path, err := safeTurnoutPath(t, from, target)
	if err != nil {
		return nil, err
	}
	for _, p := range path {
		previous, _ := t.Position(from)
		for _, e := range t.Endpoints {
			if previous.Endpoints[e.ID] != p.Endpoints[e.ID] {
				steps = append(steps, model.TurnoutInitializationStep{EndpointID: e.ID, Position: p.Endpoints[e.ID]})
			}
		}
		from = p.ID
	}
	if len(steps) == 0 {
		p, _ := t.Position(target)
		for _, e := range t.Endpoints {
			steps = append(steps, model.TurnoutInitializationStep{EndpointID: e.ID, Position: p.Endpoints[e.ID]})
		}
	}
	return steps, nil
}

func (r *RailwayService) checkInitializationSafety(ctx context.Context, blocks []string) error {
	if err := station.CheckCommandAllowed(r.station); err != nil {
		return err
	}
	p, ok := r.station.(station.StatusProvider)
	if !ok {
		return ErrTrackPowerUnknown
	}
	v, err := p.Status(ctx)
	if err != nil {
		return err
	}
	if v.TrackPower != "on" {
		if v.TrackPower == "off" {
			return ErrTrackPowerOff
		}
		return ErrTrackPowerUnknown
	}
	if v.EmergencyStop || v.ShortCircuit || v.InternalShortCircuit || v.ExternalShortCircuit || v.PowerLost || v.ProgrammingMode {
		return ErrEmergencyStopActive
	}
	if r.turnoutSignals != nil {
		r.turnoutSignals.mu.RLock()
		stopped := r.turnoutSignals.emergencyStop
		r.turnoutSignals.mu.RUnlock()
		if stopped {
			return ErrEmergencyStopActive
		}
	}
	if len(blocks) == 0 {
		return ErrRouteOccupancyUnknown
	}
	if p, ok := r.station.(station.FeedbackStateProvider); ok {
		if err := r.occupancy.SyncStationFeedback(ctx, p); err != nil {
			return err
		}
	}
	for _, id := range blocks {
		v := r.occupancy.BlockState(id).State
		if v == model.OccupancyOccupied {
			return ErrRouteOccupied
		}
		if v != model.OccupancyFree {
			return ErrRouteOccupancyUnknown
		}
	}
	return ctx.Err()
}

// InitializeTurnout is explicit only. Native readback is station quality.
func (r *RailwayService) InitializeTurnout(ctx context.Context, user model.User, id, target string) (err error) {
	ctx, finishLog := observability.BeginOperation(ctx, r.logger, "railway", "initialize_turnout")
	defer func() { finishLog(turnoutMetricResult(err)) }()
	defer func() {
		auditAction(ctx, r.store, "user", user.ID, "turnout.initialize", "turnout", id, turnoutMetricResult(err))
	}()
	if !Allowed(user.Role, PermissionDispatch) {
		return ErrPermissionDenied
	}
	r.metrics.AddTurnoutInFlight(1)
	defer r.metrics.AddTurnoutInFlight(-1)
	initializer, ok := r.station.(station.BasicAccessoryInitializer)
	if !ok {
		return station.ErrUnsupported
	}
	r.turnoutLocksMu.Lock()
	slot := r.turnoutLocks[id]
	if slot != nil && slot.refs > 0 {
		r.turnoutLocksMu.Unlock()
		return ErrTurnoutBusy
	}
	if slot == nil {
		slot = &turnoutCommandLock{}
		r.turnoutLocks[id] = slot
	}
	slot.refs++
	slot.mu.Lock()
	r.turnoutLocksMu.Unlock()
	defer func() {
		slot.mu.Unlock()
		r.turnoutLocksMu.Lock()
		slot.refs--
		if slot.refs == 0 {
			delete(r.turnoutLocks, id)
		}
		r.turnoutLocksMu.Unlock()
	}()
	t, err := r.store.GetTurnout(ctx, id)
	if err != nil {
		return err
	}
	r.overlayDeclaredTurnoutState(&t)
	if err := r.validateDeclaredTurnoutBindings(t, false); err != nil {
		return err
	}
	steps, err := initializationPlan(t, target)
	if err != nil {
		return err
	}
	definitions, err := r.store.ListBlockDefinitions(ctx)
	if err != nil {
		return err
	}
	blocks := []string{}
	for _, b := range definitions {
		for _, tid := range b.TurnoutIDs {
			if tid == id {
				blocks = append(blocks, b.ID)
				break
			}
		}
	}
	if err := r.checkInitializationSafety(ctx, blocks); err != nil {
		return err
	}
	if r.turnoutSignals == nil {
		_, signals, err := r.store.SignalConfiguration(ctx)
		if err != nil {
			return err
		}
		if len(signals) > 0 {
			return ErrSignalUnavailable
		}
	}
	if err := r.coordinator.MutateRouting(func() error { return r.store.BeginTurnoutInitialization(ctx, t, target) }); err != nil {
		return err
	}
	r.beginTurnoutCommand(id)
	var releaseSignals func()
	defer func() {
		if releaseSignals != nil {
			defer releaseSignals()
		}
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), r.confirmationTimeout)
		defer cancel()
		status := model.TurnoutCommandSucceeded
		if err != nil {
			status = model.TurnoutCommandFailed
		}
		if finish := r.coordinator.MutateRouting(func() error { return r.store.SetTurnoutCommandResult(cleanup, id, false, status) }); finish != nil {
			err = errors.Join(err, finish)
		}
		if err != nil {
			if invalidator, ok := r.station.(interface{ InvalidateBasicAccessory(int) }); ok {
				for _, e := range t.Endpoints {
					invalidator.InvalidateBasicAccessory(e.LinearAddress)
				}
			}
		}
		r.publishTurnoutState(cleanup, id)
	}()
	if r.turnoutSignals != nil {
		wait, cancel := context.WithTimeout(ctx, r.confirmationTimeout)
		release, err := r.turnoutSignals.beginTurnoutInitialization(wait, blocks)
		cancel()
		if err != nil {
			return err
		}
		releaseSignals = release
	}
	r.events.Publish(events.TurnoutCommanded, model.TurnoutCommanded{TurnoutID: id, TargetPosition: target})
	for _, step := range steps {
		if err := r.checkInitializationSafety(ctx, blocks); err != nil {
			return err
		}
		var e model.AccessoryEndpoint
		for _, candidate := range t.Endpoints {
			if candidate.ID == step.EndpointID {
				e = candidate
			}
		}
		writeCtx, cancel := context.WithCancel(ctx)
		var release func()
		if r.turnoutSignals != nil {
			release, err = r.turnoutSignals.gate.acquirePriority(writeCtx, commandOrdinary, cancel)
			if err != nil {
				cancel()
				return err
			}
		}
		_, finishStep := observability.BeginOperation(writeCtx, r.logger, "station", "initialize_accessory")
		err = r.withDeclaredTurnoutDefinition(writeCtx, t, func(guard context.Context) error {
			return initializer.InitializeBasicAccessory(guard, station.AccessoryCommand{Address: e.LinearAddress, Position: model.PhysicalAccessoryPosition(e, step.Position)})
		})
		finishStep(metricResult(err))
		if release != nil {
			release()
		}
		cancel()
		if err != nil {
			return errors.Join(ErrTurnoutTransitionFailed, err)
		}
		until := time.Now().Add(time.Duration(step.WaitAfterMS) * time.Millisecond)
		for time.Now().Before(until) {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(10 * time.Millisecond):
			}
			if err := r.checkInitializationSafety(ctx, blocks); err != nil {
				return err
			}
		}
	}
	if err := r.checkInitializationSafety(ctx, blocks); err != nil {
		return err
	}
	current, err := r.store.GetTurnout(ctx, id)
	if err != nil {
		return err
	}
	r.overlayDeclaredTurnoutState(&current)
	if current.ReportedStatus != station.AccessoryReportKnown || current.ReportedPosition != target {
		return fmt.Errorf("%w: incomplete initialization readback", ErrTurnoutTransitionFailed)
	}
	return nil
}
