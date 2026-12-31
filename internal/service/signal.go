package service

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"sort"
	"sync"
	"time"

	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/coordination"
	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/observability"
	"github.com/agm650/TrainPilot-server/internal/persistence"
	"github.com/agm650/TrainPilot-server/internal/persistence/faults"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/topology"
)

var ErrSignalUnavailable = errors.New("signal is unavailable")

const signalCommandTimeout = 2 * time.Second

type signalRuntime struct {
	ruleStable      map[string]time.Time
	journal         []model.SignalJournalEntry
	definition      model.SignalDefinition
	profile         model.SignalProfile
	state           model.SignalState
	generation      uint64
	fence           time.Time
	cancel          context.CancelFunc
	needsFallback   bool
	published       *model.SignalState
	stopRequired    bool
	delivery        signalDeliveryState
	opening         signalOpeningFilter
	selectedRoute   string
	resynchronizing bool
}

// SignalService owns runtime state. No aspect or observation is persisted.
// Status is fed by ControlService; it never competes for its status channel.
type SignalService struct {
	coordinator                 *coordination.Coordinator
	clock                       clock.Clock
	progress                    observability.WorkerProgress
	logger                      *slog.Logger
	initializingBlocks          map[string]int
	metrics                     *observability.Metrics
	store                       SignalRepository
	station                     station.CommandStation
	events                      *events.Bus
	occupancy                   *OccupancyService
	mu                          sync.RWMutex
	entries                     map[string]*signalRuntime
	status                      station.Status
	ctx                         context.Context
	cancel                      context.CancelFunc
	wake                        chan struct{}
	wg                          sync.WaitGroup
	gate                        *priorityCommandGate
	lifecycle                   sync.Mutex
	reloadMu                    sync.Mutex
	configurationValid          bool
	lastLayoutSequence          uint64
	feedbackEpoch               station.FeedbackState
	feedbackEpochKnown          bool
	calculationRevision         uint64
	lastCalculationInputs       map[string]BALSignalInput
	refreshInterval             time.Duration
	queue                       *signalCommandQueue
	openingDelay                time.Duration
	routingReadMu               sync.Mutex
	routing                     persistence.SignalRoutingSnapshot
	routingUnavailable          bool
	turnoutDefinitions          map[string]model.Turnout
	turnoutBlocks               map[string]bool
	ruleGraph                   *topology.Graph
	turnoutBlockIDs             map[string]string
	turnoutEpoch                uint64
	freshTurnouts               map[string]string
	freshTurnoutSynchronization map[string]map[int]station.AccessorySynchronization
	turnoutRetryAt              map[string]time.Time
	turnoutProbeRunning         bool
	turnoutProbeCancel          context.CancelFunc
	routeWasAvailable           bool
	resyncInterval              time.Duration
	lastResyncWrite             time.Time
	routeDirections             map[string]map[model.SignalPlacement]bool
	emergencyStop               bool
}

func NewSignalService(db SignalRepository, st station.CommandStation, bus *events.Bus, occupancy *OccupancyService) *SignalService {
	c := coordination.New()
	if occupancy != nil && occupancy.coordinator != nil {
		c = occupancy.coordinator
	}
	return &SignalService{coordinator: c, openingDelay: DefaultSignalOpeningDelay, resyncInterval: DefaultSignalResyncInterval, store: db, station: st, events: bus, occupancy: occupancy, entries: map[string]*signalRuntime{}, wake: make(chan struct{}, 1), gate: newPriorityCommandGate()}
}

func (s *SignalService) Coordinator() *coordination.Coordinator { return s.coordinator }

func (s *SignalService) SetLogger(logger *slog.Logger) { s.logger = logger }

func (s *SignalService) Start(ctx context.Context) error {
	s.lifecycle.Lock()
	defer s.lifecycle.Unlock()
	s.mu.Lock()
	if s.cancel != nil {
		s.mu.Unlock()
		return errors.New("signal service already started")
	}
	s.ctx, s.cancel = context.WithCancel(ctx)
	s.queue = newSignalCommandQueue()
	s.mu.Unlock()
	if err := s.Reload(ctx); err != nil {
		s.mu.Lock()
		s.cancel()
		s.cancel = nil
		s.mu.Unlock()
		return err
	}
	ch, overflow, unsubscribe := s.events.SubscribeTypesWithOverflow(64, events.LayoutImported, events.BlockOccupancyChanged, events.RouteReserved, events.RouteActivated, events.RouteReleased, events.TurnoutStateChanged, events.TurnoutCommanded)
	s.wg.Add(1)
	go s.runCommands(s.ctx, s.queue)
	s.wg.Add(1)
	s.progress.Beat()
	go func() {
		defer s.wg.Done()
		defer s.progress.Stop()
		defer unsubscribe()
		var reports <-chan station.ExtendedAccessoryStateEvent
		if p, ok := s.station.(station.ExtendedAccessoryStateEventProvider); ok {
			reports = p.ExtendedAccessoryStateEvents()
		}
		if p, ok := s.station.(station.StatusProvider); ok {
			probe, cancel := context.WithTimeout(s.ctx, signalCommandTimeout)
			status, err := p.Status(probe)
			cancel()
			if err == nil {
				s.ObserveStatus(status)
			}
		}
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-s.ctx.Done():
				return
			case report, ok := <-reports:
				if !ok {
					reports = nil
				} else {
					s.observeReport(report)
				}
			case <-overflow:
				_ = s.Reload(s.ctx) // A lost boundary invalidates all cached observations.
			case e, ok := <-ch:
				if !ok {
					return
				}
				if e.Type == events.LayoutImported {
					_ = s.reloadForEvent(s.ctx, e.Sequence)
				}
			case <-s.wake:
			case <-ticker.C:
			}
			s.reconcile()
			s.progress.Beat()
		}
	}()
	return nil
}

func (s *SignalService) WorkerReady() bool { return s.progress.Healthy(5 * time.Second) }

func (s *SignalService) Close() {
	s.lifecycle.Lock()
	defer s.lifecycle.Unlock()
	s.mu.Lock()
	if s.cancel == nil {
		s.mu.Unlock()
		return
	}
	s.cancel()
	s.resetRouteObservationsLocked()
	for _, r := range s.entries {
		s.invalidateLocked(r, "stopped")
	}
	s.publishAllLocked()
	s.mu.Unlock()
	s.wg.Wait()
	s.mu.Lock()
	s.cancel = nil
	s.mu.Unlock()
}

func (s *SignalService) notify() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *SignalService) Reload(ctx context.Context) error {
	s.reloadMu.Lock()
	defer s.reloadMu.Unlock()
	return s.reloadLocked(ctx)
}

func (s *SignalService) reloadForEvent(ctx context.Context, sequence uint64) error {
	s.reloadMu.Lock()
	defer s.reloadMu.Unlock()
	if sequence <= s.lastLayoutSequence {
		return nil
	}
	s.Invalidate("configuration_unavailable")
	return errors.Join(s.resetLayoutOccupancy(ctx), s.reloadLocked(ctx))
}

func (s *SignalService) reloadLocked(ctx context.Context) error {
	profiles, definitions, err := s.store.SignalConfiguration(ctx)
	if err != nil {
		s.Invalidate("configuration_unavailable")
		return err
	}
	directions := map[string]map[model.SignalPlacement]bool{}
	layout, err := s.store.ExportLayout(ctx)
	if err != nil {
		s.Invalidate("configuration_unavailable")
		return err
	}
	var graph *topology.Graph
	needsGraph := len(layout.Routes) > 0
	for _, p := range profiles {
		needsGraph = needsGraph || p.SelectionRules != nil
	}
	if needsGraph {
		graph, err = topology.Build(layout)
		if err != nil {
			s.Invalidate("invalid_configuration")
			return err
		}
		for _, route := range layout.Routes {
			excluded := map[string]bool{}
			for _, t := range layout.TurnoutTopologies {
				if route.TurnoutStates[t.TurnoutID] == "" {
					excluded[t.TurnoutID] = true
				}
			}
			path, found := graph.FindPath(route.EntryNodeID, route.ExitNodeID, topology.PathConstraints{RequiredTurnoutPositions: route.TurnoutStates, ExcludedTurnouts: excluded})
			if !found {
				continue
			}
			directions[route.ID] = map[model.SignalPlacement]bool{}
			for _, step := range path.Traversals {
				if step.TrackSection != nil {
					directions[route.ID][model.SignalPlacement{TrackSectionID: step.TrackSection.TrackSectionID, EntryNodeID: step.TrackSection.FromNodeID}] = true
				}
			}
		}
	}
	byProfile := map[string]model.SignalProfile{}
	for _, p := range profiles {
		byProfile[p.ID] = p
	}
	next := map[string]*signalRuntime{}
	for _, d := range definitions {
		p := byProfile[d.ProfileID]
		state, err := model.NewSignalState(d, p)
		if err != nil {
			s.Invalidate("invalid_configuration")
			return err
		}
		d, _ = model.NormalizeSignalDefinition(d, p)
		next[d.ID] = &signalRuntime{definition: d, profile: p, state: state, fence: time.Now(), needsFallback: true, stopRequired: true, resynchronizing: true}
	}
	s.mu.Lock()
	for id, r := range s.entries {
		if r.cancel != nil {
			r.cancel()
		}
		if replacement := next[id]; replacement != nil {
			replacement.journal = append([]model.SignalJournalEntry(nil), r.journal...)
		}
	}
	s.entries = next
	s.ruleGraph = graph
	s.turnoutBlocks = map[string]bool{}
	s.turnoutBlockIDs = map[string]string{}
	for _, block := range layout.Blocks {
		if len(block.TurnoutIDs) > 0 {
			s.turnoutBlocks[block.ID] = true
		}
		for _, id := range block.TurnoutIDs {
			s.turnoutBlockIDs[id] = block.ID
		}
	}
	s.turnoutDefinitions = map[string]model.Turnout{}
	for _, t := range layout.Turnouts {
		s.turnoutDefinitions[t.ID] = t
	}
	s.resetRouteObservationsLocked()
	s.routeDirections = directions
	s.lastCalculationInputs = nil
	s.configurationValid = true
	s.lastLayoutSequence = s.events.CurrentSequence()
	for _, r := range next {
		s.setReasonLocked(r)
	}
	s.publishAllLocked()
	s.mu.Unlock()
	s.notify()
	return nil
}

// ApplyLayout cancels the old configuration before its transaction can commit.
// Even a failed import reloads the retained definitions at their stop fallback.
func (s *SignalService) ApplyLayout(ctx context.Context, apply func() error) error {
	s.reloadMu.Lock()
	defer s.reloadMu.Unlock()
	return s.applyLayoutLocked(ctx, apply)
}

func (s *SignalService) applyLayoutLocked(ctx context.Context, apply func() error) error {
	s.Invalidate("configuration_unavailable")
	release, err := s.gate.acquire(ctx, true)
	if err == nil {
		defer release()
		err = apply()
	}
	reloadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), signalCommandTimeout)
	defer cancel()
	err = errors.Join(err, s.resetLayoutOccupancy(reloadCtx))
	return errors.Join(err, s.reloadLocked(reloadCtx))
}

func (s *SignalService) Signals() []model.Signal {
	s.reloadMu.Lock()
	defer s.reloadMu.Unlock()
	return s.signalsLocked()
}

// WithConfigurationSnapshot prevents imports, CRUD and mode changes from
// mixing runtime definitions with metadata read by the snapshot callback.
// The callback must not call Signals/Reload or mutate signal configuration.
func (s *SignalService) WithConfigurationSnapshot(read func([]model.Signal) error) error {
	s.reloadMu.Lock()
	defer s.reloadMu.Unlock()
	return read(s.signalsLocked())
}

func (s *SignalService) signalsLocked() []model.Signal {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]model.Signal, 0, len(s.entries))
	for _, r := range s.entries {
		d := r.definition
		d.Routes = append([]model.SignalRouteBinding(nil), d.Routes...)
		d.Endpoint.AspectCodes = make(map[model.SignalAspectID]int, len(r.definition.Endpoint.AspectCodes))
		for id, code := range r.definition.Endpoint.AspectCodes {
			d.Endpoint.AspectCodes[id] = code
		}
		d.Endpoint.AspectBindings = make(map[model.SignalAspectID]string, len(r.definition.Endpoint.AspectBindings))
		for id, function := range r.definition.Endpoint.AspectBindings {
			d.Endpoint.AspectBindings[id] = function
		}
		result = append(result, model.Signal{Definition: d, State: cloneSignalState(r.state)})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Definition.ID < result[j].Definition.ID })
	return result
}

func (s *SignalService) Snapshot() []model.SignalState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]model.SignalState, 0, len(s.entries))
	for _, r := range s.entries {
		result = append(result, cloneSignalState(r.state))
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}

func (s *SignalService) State(id string) (model.SignalState, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r := s.entries[id]
	if r == nil {
		return model.SignalState{}, faults.ErrNotFound
	}
	return cloneSignalState(r.state), nil
}

func cloneSignalState(v model.SignalState) model.SignalState {
	if v.CommandedAspect != nil {
		x := *v.CommandedAspect
		v.CommandedAspect = &x
	}
	if v.ReportedAspect != nil {
		x := *v.ReportedAspect
		v.ReportedAspect = &x
	}
	if v.ReportQuality != nil {
		x := *v.ReportQuality
		v.ReportQuality = &x
	}
	if v.Error != nil {
		x := *v.Error
		v.Error = &x
	}
	return v
}

func signalPowerUsable(v station.Status) bool {
	return v.Connectivity == station.Online && v.TrackPower == "on" && !v.ShortCircuit && !v.InternalShortCircuit && !v.ExternalShortCircuit && !v.PowerLost && !v.ProgrammingMode
}

func (s *SignalService) usableLocked() bool {
	if !s.configurationValid {
		return false
	}
	if !signalPowerUsable(s.status) {
		return false
	}
	if p, ok := s.station.(station.HealthProvider); ok && p.Health().Connectivity != station.Online {
		return false
	}
	return true
}

func (s *SignalService) ObserveStatus(v station.Status) {
	s.mu.Lock()
	was := signalPowerUsable(s.status)
	s.status = v
	if signalPowerUsable(v) != was {
		s.resetRouteObservationsLocked()
	}
	if v.EmergencyStop && !s.emergencyStop {
		s.emergencyStop = true
		for _, r := range s.entries {
			s.invalidateLocked(r, "emergency_stop")
		}
	}
	if !signalPowerUsable(v) || !was {
		for _, r := range s.entries {
			s.invalidateLocked(r, "station_or_power_unavailable")
			s.setReasonLocked(r)
		}
	}
	s.publishAllLocked()
	s.mu.Unlock()
	s.notify()
}

func (s *SignalService) Invalidate(reason string) {
	s.mu.Lock()
	if reason == "configuration_unavailable" || reason == "invalid_configuration" {
		s.configurationValid = false
	}
	for _, r := range s.entries {
		s.invalidateLocked(r, reason)
	}
	s.publishAllLocked()
	s.mu.Unlock()
	s.notify()
}

func (s *SignalService) invalidateLocked(r *signalRuntime, reason string) {
	r.ruleStable = map[string]time.Time{}
	if r.cancel != nil {
		r.cancel()
		r.cancel = nil
	}
	r.generation++
	r.fence = time.Now()
	r.state = model.SignalState{ID: r.definition.ID, ComputedAspect: r.definition.FallbackAspect, DesiredAspect: r.definition.FallbackAspect, InhibitedReason: reason}
	r.needsFallback = true
	r.stopRequired = true
	r.delivery.resetRetry()
	r.opening = signalOpeningFilter{}
	r.resynchronizing = true
}

func (s *SignalService) setReasonLocked(r *signalRuntime) {
	switch {
	case !s.station.Capabilities().ExtendedAccessoryControl:
		r.state.InhibitedReason = "unsupported"
	case s.signalCommandErrorLocked(r, r.definition.FallbackAspect) != nil:
		r.state.InhibitedReason = "unsupported_endpoint"
	case !s.usableLocked():
		r.state.InhibitedReason = "station_or_power_unavailable"
	default:
		r.state.InhibitedReason = ""
	}
}

func (s *SignalService) reconcile() {
	if err := s.refreshSignalRouting(s.ctx); err != nil {
		s.Invalidate("route_unavailable")
		return
	}
	if s.occupancy != nil {
		if err := s.refreshSignalOccupancy(s.ctx); err != nil {
			s.Invalidate("occupancy_unavailable")
			return
		}
	}
	snapshot := s.occupancySnapshot()
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.publishAllLocked()
	if s.ctx.Err() != nil {
		return
	}
	s.syncFeedbackEpochLocked()
	if available := s.usableLocked(); available != s.routeWasAvailable {
		s.resetRouteObservationsLocked()
		s.routeWasAvailable = available
	}
	s.startTurnoutProbeLocked()
	s.calculateLocked(snapshot)
	for id, r := range s.entries {
		if !s.usableLocked() {
			if r.state.CommandedAspect != nil || r.state.Pending {
				s.invalidateLocked(r, "station_or_power_unavailable")
			}
			s.setReasonLocked(r)
			continue
		}
		if s.signalCommandErrorLocked(r, r.definition.FallbackAspect) != nil {
			if r.state.CommandedAspect != nil || r.state.Pending {
				s.invalidateLocked(r, "unsupported_endpoint")
			}
			r.state.Synchronized = false
			s.setReasonLocked(r)
			continue
		}
		if r.definition.Mode == model.SignalModeManual {
			s.setReasonLocked(r)
			desired, _ := r.profile.Aspect(r.state.DesiredAspect)
			if !s.aspectAllowedLocked(r, desired.ID) {
				s.invalidateLocked(r, "protected_block_not_free")
			}
			occupancyKnown := r.profile.RuleSetID == model.SignalRuleSetDirection3 || knownSignalOccupancy(snapshot, r.definition.ProtectedBlockID)
			r.state.Synchronized = r.state.Error == nil && !r.stopRequired && occupancyKnown && s.routeOpeningAllowedLocked(r)
			if route := s.routeSelectionLocked(r); route != nil {
				r.state.InhibitedReason = route.Reason
			}
		}
		target := r.state.DesiredAspect
		if r.stopRequired {
			target = r.definition.FallbackAspect
		}
		if !r.needsFallback && r.state.CommandedAspect != nil && *r.state.CommandedAspect == target {
			if !r.delivery.refreshDue(s.businessNow(), s.refreshInterval) {
				continue
			}
		}
		if !r.delivery.retryReady(s.businessNow()) {
			continue
		}
		if r.state.Pending || !s.station.Capabilities().ExtendedAccessoryControl {
			continue
		}
		if r.state.Error != nil && !r.needsFallback {
			continue
		}
		r.needsFallback = false
		r.state.Pending = true
		r.generation++
		generation := r.generation
		r.fence = time.Now()
		ctx, cancel := context.WithCancel(s.ctx)
		r.cancel = cancel
		r.state.DesiredAspect = target
		aspect, _ := r.profile.Aspect(target)
		restrictive := aspect.Role == model.SignalRoleStop
		if _, err := s.enqueueSignalLocked(ctx, cancel, id, r, generation, target, restrictive); err != nil {
			cancel()
			r.cancel = nil
			r.state.Pending = false
			r.needsFallback = true
		}
	}
}

func (s *SignalService) signalCommandErrorLocked(r *signalRuntime, target model.SignalAspectID) error {
	return station.ValidateExtendedAccessoryCommand(s.station, station.ExtendedAccessoryCommand{Address: r.definition.Endpoint.LinearAddress, Aspect: r.definition.Endpoint.AspectCodes[target]})
}

func (s *SignalService) dispatchSignal(ctx context.Context, id string, r *signalRuntime, generation uint64, target model.SignalAspectID, restrictive bool) error {
	priority := commandOrdinary
	if restrictive {
		priority = commandSignalStop
	}
	s.mu.RLock()
	var activeCancel context.CancelFunc
	needsRouting := !restrictive || (r.profile.RuleSetID == model.SignalRuleSetProtectedBAL4 || r.profile.RuleSetID == model.SignalRuleSetDeclarative) && target != r.definition.FallbackAspect
	if s.entries[id] == r && r.generation == generation {
		activeCancel = r.cancel
	}
	s.mu.RUnlock()
	err := ctx.Err()
	if err == nil && needsRouting && s.occupancy != nil {
		// Queries run outside the write gate. A superseded target must not
		// cancel shared SQLite reads; generation is checked after acquisition.
		err = s.refreshSignalOccupancy(s.ctx)
	}
	var release func()
	if err == nil {
		release, err = s.gate.acquirePriority(ctx, priority, activeCancel)
	}
	if err == nil {
		send := func(writeCtx context.Context) error {
			snapshot := s.occupancySnapshot()
			s.mu.Lock()
			s.calculateLocked(snapshot)
			valid := s.entries[id] == r && r.generation == generation && s.usableLocked() && s.aspectAllowedLocked(r, target) && (restrictive || !s.emergencyStop)
			command := station.ExtendedAccessoryCommand{Address: r.definition.Endpoint.LinearAddress, Aspect: r.definition.Endpoint.AspectCodes[target]}
			s.mu.Unlock()
			if !valid {
				return ErrSignalUnavailable
			}
			_, finishLog := observability.BeginOperation(writeCtx, s.logger, "station", "extended_accessory")
			started := time.Now()
			err := station.SendExtendedAccessory(writeCtx, s.station, command)
			s.mu.RLock()
			metrics := s.metrics
			s.mu.RUnlock()
			metrics.ObserveStationCommand("extended_accessory", err, time.Since(started))
			finishLog(metricResult(err))
			return err
		}
		if !needsRouting {
			err = send(ctx)
		} else {
			err = s.withFreshRouting(ctx, send)
		}
		release()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.publishAllLocked()
	if s.entries[id] != r || r.generation != generation {
		s.publishSignalFailedLocked(r, target, "preempted", generation)
		return ErrSafetyPreempted
	}
	if err == nil && (!s.usableLocked() || !s.aspectAllowedLocked(r, target) || !restrictive && s.emergencyStop) {
		s.invalidateLocked(r, "safety_changed")
		s.notify()
		s.publishSignalFailedLocked(r, target, "safety_changed", generation)
		return ErrSafetyPreempted
	}
	r.cancel = nil
	r.state.Pending = false
	if err != nil {
		r.state.Error = &model.SignalError{Code: "command_failed", Message: "extended accessory command failed"}
		r.state.CommandedAspect = nil
		r.state.ReportedAspect = nil
		r.state.ReportQuality = nil
		r.state.ComputedAspect = r.definition.FallbackAspect
		r.state.DesiredAspect = r.definition.FallbackAspect
		r.state.Synchronized = false
		r.stopRequired = true
		r.resynchronizing = true
		r.needsFallback = true
		s.scheduleRetryLocked(r)
		s.publishSignalFailedLocked(r, target, "command_failed", generation)
		return err
	}
	value := target
	r.state.CommandedAspect = &value
	r.state.Error = nil
	r.delivery.sent(s.businessNow())
	if !restrictive && r.resynchronizing {
		if r.definition.Mode == model.SignalModeAutomatic {
			s.lastResyncWrite = r.delivery.lastSent
		}
		r.resynchronizing = false
	}
	if target == r.definition.FallbackAspect {
		r.stopRequired = false
	}
	// Publish the successful write with the calculation that follows its stop
	// boundary, rather than briefly exposing a stale "synchronizing" reason.
	s.calculateLocked(s.occupancySnapshot())
	s.publishSignalCommandedLocked(r, target)
	s.notify()
	return nil
}

func (s *SignalService) observeReport(e station.ExtendedAccessoryStateEvent) {
	if s.logger != nil {
		s.logger.Debug("signal feedback", "component", "signals", "operation", "extended_accessory", "phase", "observation", "result", e.State, "reason", "asynchronous", "address", e.Address, "quality", e.Quality)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.publishAllLocked()
	if !s.usableLocked() {
		return
	}
	for _, r := range s.entries {
		if r.definition.Endpoint.LinearAddress != e.Address || e.ObservedAt.IsZero() || e.ObservedAt.Before(r.fence) {
			continue
		}
		if r.state.CommandedAspect == nil && !r.state.Pending {
			continue
		}
		r.state.ReportedAspect = nil
		r.state.ReportQuality = nil
		if !e.HasKnownAspect() || !e.Quality.Valid() {
			if !r.state.Pending {
				s.resetReportedSignalLocked(r)
			}
			continue
		}
		for id, code := range r.definition.Endpoint.AspectCodes {
			if code == *e.Aspect {
				value, quality := id, e.Quality
				r.state.ReportedAspect = &value
				r.state.ReportQuality = &quality
				break
			}
		}
		if !r.state.Pending && (r.state.ReportedAspect == nil || *r.state.ReportedAspect != *r.state.CommandedAspect) {
			s.resetReportedSignalLocked(r)
		}
	}
	s.notify()
}

func (s *SignalService) publishAllLocked() {
	defer s.updateSignalMetricsLocked()
	// Share one coherent occupancy copy for the whole publication batch.
	// Journal maintenance must not clone every block once for every signal.
	snapshot := s.occupancySnapshot()
	for _, r := range s.entries {
		s.publishStateSnapshotLocked(r, snapshot)
	}
}

func (s *SignalService) publishStateLocked(r *signalRuntime) {
	defer s.updateSignalMetricsLocked()
	s.publishStateSnapshotLocked(r, s.occupancySnapshot())
}

func (s *SignalService) publishStateSnapshotLocked(r *signalRuntime, snapshot OccupancySnapshot) {
	if r.published != nil && reflect.DeepEqual(*r.published, r.state) {
		s.recordSignalJournalSnapshotLocked(r, events.Event{Timestamp: time.Now().UTC()}, "context", r.state.DesiredAspect, r.state.InhibitedReason, 0, snapshot)
		return
	}
	state := cloneSignalState(r.state)
	saved := cloneSignalState(state)
	r.published = &saved
	e := s.events.Publish(events.SignalAspectChanged, state)
	s.recordSignalJournalSnapshotLocked(r, e, "state", state.DesiredAspect, state.InhibitedReason, 0, snapshot)
}
