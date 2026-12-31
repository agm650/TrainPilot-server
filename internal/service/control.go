package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/lifecycle"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/observability"
	"github.com/agm650/TrainPilot-server/internal/persistence"
	"github.com/agm650/TrainPilot-server/internal/persistence/faults"
	"github.com/agm650/TrainPilot-server/internal/station"
)

var (
	ErrEmergencyStopActive = errors.New("emergency stop is active")
	ErrTrackPowerOff       = errors.New("track power is off")
	ErrTrackPowerUnknown   = errors.New("track power state is unknown")
	ErrSafetyPreempted     = errors.New("command was preempted by a safety command")
)

type ControlService struct {
	workers                      lifecycle.Workers
	sweepProgress                observability.WorkerProgress
	inventoryAvailable           atomic.Bool
	logger                       *slog.Logger
	sweepMu                      sync.Mutex
	storageFault                 atomic.Uint64 // Nonzero while the live lease inventory is uncertain.
	faultMu                      sync.Mutex
	faultStopSent                bool
	faultSince                   time.Time
	faultStopRequired            bool
	recoveredOffs                atomic.Bool
	store                        ControlRepository
	station                      station.CommandStation
	events                       *events.Bus
	clock                        clock.Clock
	leaseTTL, stopGrace, monitor time.Duration
	stop                         chan struct{}
	once                         sync.Once
	commands                     *priorityCommandGate
	safetyMu                     sync.RWMutex
	trackPowerKnown              bool
	trackPowerOn                 bool
	emergencyStopActive          bool
	safetyEpoch                  uint64
	statusMu                     sync.Mutex
	lastStationStatus            *station.Status
	locoStateMu                  sync.RWMutex
	lastDirection                map[string]station.Direction
	metrics                      *observability.Metrics
	occupancy                    *OccupancyService
	occupancyProviderID          string
	occupancyPowerMu             sync.Mutex
	momentaryMu                  sync.Mutex
	momentary                    map[momentaryKey]heldMomentaryFunction
	clientConnections            map[string]int
	clientGenerations            map[string]uint64
	signals                      *SignalService
	safetyDispatchBudget         time.Duration
}

// SetSignalService is configured before Start. Control remains the sole
// consumer of the station's status event channel.
func (c *ControlService) SetSignalService(signals *SignalService) {
	c.signals = signals
	if signals != nil {
		signals.gate = c.commands
	}
}

func NewControlService(s ControlRepository, st station.CommandStation, b *events.Bus, c clock.Clock, leaseTTL, stopGrace, monitor time.Duration) *ControlService {
	return &ControlService{store: s, station: st, events: b, clock: c, leaseTTL: leaseTTL, stopGrace: stopGrace, monitor: monitor, stop: make(chan struct{}), commands: newPriorityCommandGate(), lastDirection: make(map[string]station.Direction), momentary: make(map[momentaryKey]heldMomentaryFunction), clientConnections: make(map[string]int), clientGenerations: make(map[string]uint64)}
}
func (c *ControlService) SetLogger(logger *slog.Logger) { c.logger = logger }
func (c *ControlService) SetMetrics(metrics *observability.Metrics) {
	c.metrics = metrics
	metrics.RegisterWorkerProgress("lease_monitor", &c.sweepProgress, max(5*time.Second, 3*c.monitor))
	metrics.RegisterControlSafetyState(c.metricSafetySnapshot)
	metrics.RegisterStationLastSeen(func() *time.Time {
		if provider, ok := c.station.(station.HealthProvider); ok {
			return provider.Health().LastSeen
		}
		return nil
	})
}
func (c *ControlService) metricSafetySnapshot() (known, on, emergency bool) {
	known, on, emergency = c.safetySnapshot()
	if provider, ok := c.station.(station.HealthProvider); ok && provider.Health().Connectivity != station.Online {
		known = false
	}
	c.statusMu.Lock()
	if c.lastStationStatus != nil && c.lastStationStatus.TrackPower == "unknown" {
		known = false
	}
	c.statusMu.Unlock()
	return known, on, emergency
}
func (c *ControlService) InventoryAvailable() bool { return c.inventoryAvailable.Load() }

// SetSafetyDispatchBudget configures the measured server-side target before
// Start. It never drops a safety command when the target is exceeded.
func (c *ControlService) SetSafetyDispatchBudget(budget time.Duration) {
	if budget > 0 {
		c.safetyDispatchBudget = budget
	}
}

func (c *ControlService) observeSafetyResult(ctx context.Context, operation string, start time.Time, err error) {
	c.metrics.ObserveSafetyCompletion(operation, metricResult(err), time.Since(observability.OperationStarted(ctx, start)))
}

func (c *ControlService) observeSafetyDispatch(operation string, started time.Time) {
	budget := c.safetyDispatchBudget
	if budget == 0 {
		budget = 100 * time.Millisecond
	}
	c.metrics.ObserveSafetyDispatch(operation, time.Since(started), budget)
}

func (c *ControlService) SetOccupancyProvider(occupancy *OccupancyService, providerID string) {
	c.occupancy = occupancy
	c.occupancyProviderID = providerID
}

func (c *ControlService) Start() { c.StartContext(context.Background()) }

func (c *ControlService) StartContext(parent context.Context) {
	select {
	case <-c.stop:
		return
	default:
	}
	workerCtx, started := c.workers.Begin(parent)
	if !started {
		return
	}
	if c.metrics != nil {
		probe, cancel := context.WithTimeout(workerCtx, 250*time.Millisecond)
		leases, err := c.store.LiveLeases(probe, c.clock.Now())
		cancel()
		if err == nil {
			c.metrics.SetActiveLeases(len(leases))
		}
		if provider, ok := c.station.(station.HealthProvider); ok {
			c.metrics.SetStationState(string(provider.Health().Connectivity))
		}
	}
	if provider, ok := c.station.(station.HealthProvider); ok {
		c.updateOccupancyProviderAvailabilityContext(workerCtx, provider.Health().Connectivity)
	}
	c.sweepProgress.Beat()
	c.workers.Go(func(ctx context.Context) {
		defer c.sweepProgress.Stop()
		ticker := time.NewTicker(c.monitor)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				c.Sweep(ctx)
				c.sweepProgress.Beat()
			case <-ctx.Done():
				return
			}
		}
	})

	if provider, ok := c.station.(station.StatusEventProvider); ok {
		c.workers.Go(func(ctx context.Context) {
			for {
				select {
				case status, ok := <-provider.StatusEvents():
					if !ok {
						return
					}
					c.publishStationStatusChangesContext(ctx, status)
				case <-ctx.Done():
					return
				}
			}
		})
	}
}
func (c *ControlService) Close()                         { c.once.Do(func() { close(c.stop); c.workers.Cancel() }) }
func (c *ControlService) Wait(ctx context.Context) error { return c.workers.Wait(ctx) }

func (c *ControlService) WorkerReady() bool {
	select {
	case <-c.stop:
		return false
	default:
	}
	return c.sweepProgress.Healthy(max(5*time.Second, 3*c.monitor))
}

func (c *ControlService) currentSafetyEpoch() uint64 {
	c.safetyMu.RLock()
	defer c.safetyMu.RUnlock()
	return c.safetyEpoch
}

func (c *ControlService) preemptOrdinaryCommands() {
	c.safetyMu.Lock()
	c.safetyEpoch++
	c.safetyMu.Unlock()
}

func (c *ControlService) rememberLocoDirection(locomotiveID string, direction station.Direction) {
	c.locoStateMu.Lock()
	c.lastDirection[locomotiveID] = direction
	c.locoStateMu.Unlock()
}

func (c *ControlService) stopDirection(locomotiveID string) station.Direction {
	c.locoStateMu.RLock()
	direction := c.lastDirection[locomotiveID]
	c.locoStateMu.RUnlock()
	if !direction.Valid() {
		return station.Forward
	}
	return direction
}

func (c *ControlService) observeSafetyStatus(status station.Status) {
	c.safetyMu.Lock()
	defer c.safetyMu.Unlock()

	if status.TrackPower == "on" || status.TrackPower == "off" {
		on := status.TrackPower == "on"
		if !on && (!c.trackPowerKnown || c.trackPowerOn) {
			c.safetyEpoch++
		}
		c.trackPowerKnown = true
		c.trackPowerOn = on
	}
	if status.EmergencyStop && !c.emergencyStopActive {
		c.safetyEpoch++
		c.emergencyStopActive = true
	}
}

func (c *ControlService) setTrackPowerState(enabled bool) {
	c.safetyMu.Lock()
	if !enabled && (!c.trackPowerKnown || c.trackPowerOn) {
		c.safetyEpoch++
	}
	c.trackPowerKnown = true
	c.trackPowerOn = enabled
	c.safetyMu.Unlock()
}

func (c *ControlService) setEmergencyStopState(active bool) {
	c.safetyMu.Lock()
	if active && !c.emergencyStopActive {
		c.safetyEpoch++
	}
	c.emergencyStopActive = active
	c.safetyMu.Unlock()
}

func (c *ControlService) safetySnapshot() (powerKnown, powerOn, emergencyStop bool) {
	c.safetyMu.RLock()
	defer c.safetyMu.RUnlock()
	return c.trackPowerKnown, c.trackPowerOn, c.emergencyStopActive
}

func (c *ControlService) ensureTrackPowerKnown(ctx context.Context) error {
	known, _, _ := c.safetySnapshot()
	if known {
		return nil
	}
	provider, ok := c.station.(station.StatusProvider)
	if !ok {
		return nil
	}
	status, err := provider.Status(ctx)
	if err != nil {
		return err
	}
	c.observeSafetyStatus(status)
	return nil
}

func (c *ControlService) checkDriveAllowed(allowStop bool) error {
	known, on, emergencyStop := c.safetySnapshot()
	if allowStop {
		return nil
	}
	if c.storageFault.Load() != 0 {
		return ErrStorageUnavailable
	}
	if emergencyStop {
		return ErrEmergencyStopActive
	}
	if !known {
		return ErrTrackPowerUnknown
	}
	if !on {
		return ErrTrackPowerOff
	}
	return nil
}

func (c *ControlService) validateCommandLease(ctx context.Context, leaseID, locomotiveID, sessionID string) error {
	lease, err := c.store.GetLease(ctx, leaseID)
	if err != nil {
		return err
	}
	if lease.LocomotiveID != locomotiveID || lease.SessionID != sessionID || lease.State != model.LeaseActive || !lease.ExpiresAt.After(c.clock.Now()) {
		return faults.ErrNotFound
	}
	return nil
}

func (c *ControlService) renewCommandLease(ctx context.Context, id, loco, session string) error {
	now := c.clock.Now()
	return c.store.RenewActiveLeaseForCommand(ctx, id, loco, session, now, now.Add(c.leaseTTL))
}

// The command gate orders dispatch with takeover. A safety command still
// needs a current owner but must reach the driver before any renewal write.
func (c *ControlService) admitLeaseCommand(ctx context.Context, id, loco, session string, safety bool) error {
	if safety {
		return c.validateCommandLease(ctx, id, loco, session)
	}
	return c.renewCommandLease(ctx, id, loco, session)
}

func (c *ControlService) publishStationStatusChanges(status station.Status) {
	c.publishStationStatusChangesContext(context.Background(), status)
}

func (c *ControlService) publishStationStatusChangesContext(ctx context.Context, status station.Status) {
	if c.signals != nil && !signalPowerUsable(status) {
		c.signals.ObserveStatus(status)
	}
	c.observeSafetyStatus(status)
	c.updateOccupancyTrackPower(ctx, status)
	c.updateOccupancyProviderAvailabilityContext(ctx, status.Connectivity)
	if c.signals != nil && signalPowerUsable(status) {
		c.signals.ObserveStatus(status)
	}
	_, _, status.EmergencyStop = c.safetySnapshot()

	c.statusMu.Lock()
	defer c.statusMu.Unlock()

	previous := c.lastStationStatus
	current := status
	c.lastStationStatus = &current

	if previous == nil || previous.Connectivity != status.Connectivity {
		from := "unknown"
		if previous != nil {
			from = string(previous.Connectivity)
		}
		c.metrics.ObserveStationTransition(from, string(status.Connectivity))
		c.events.Publish(events.StationStatusChanged, model.StationStatusChanged{Connectivity: status.Connectivity, LastSeen: status.LastSeen})
	}

	if (status.TrackPower == "on" || status.TrackPower == "off") &&
		(previous == nil || previous.TrackPower != status.TrackPower) {
		c.events.Publish(events.TrackPowerChanged, model.TrackPowerChanged{Enabled: status.TrackPower == "on"})
	}

	if previous == nil || previous.EmergencyStop != status.EmergencyStop {
		c.events.Publish(events.TrackEmergencyStop, model.TrackEmergencyStop{Active: status.EmergencyStop})
	}
}

func (c *ControlService) updateOccupancyProviderAvailability(connectivity station.Connectivity) {
	c.updateOccupancyProviderAvailabilityContext(context.Background(), connectivity)
}

func (c *ControlService) updateOccupancyProviderAvailabilityContext(ctx context.Context, connectivity station.Connectivity) {
	if c.occupancy == nil || c.occupancyProviderID == "" {
		return
	}
	if provider, ok := c.station.(station.FeedbackStateProvider); ok {
		_ = c.occupancy.SyncStationFeedback(ctx, provider)
		return
	}
	available := connectivity == station.Online
	_ = c.occupancy.SetProviderAvailable(ctx, c.occupancyProviderID, available)
	_ = c.occupancy.SetProviderAvailable(ctx, "*", available)
}

func (c *ControlService) rememberTrackPower(enabled bool) {
	c.setTrackPowerState(enabled)

	c.statusMu.Lock()
	defer c.statusMu.Unlock()

	if c.lastStationStatus == nil {
		c.lastStationStatus = &station.Status{
			Connectivity: station.Degraded,
			TrackPower:   "unknown",
		}
	}
	if enabled {
		c.lastStationStatus.TrackPower = "on"
	} else {
		c.lastStationStatus.TrackPower = "off"
	}
}

func (c *ControlService) rememberEmergencyStop(active bool) {
	if c.signals != nil {
		c.signals.SetEmergencyStop(active)
	}
	c.setEmergencyStopState(active)

	c.statusMu.Lock()
	defer c.statusMu.Unlock()

	if c.lastStationStatus == nil {
		c.lastStationStatus = &station.Status{
			Connectivity: station.Degraded,
			TrackPower:   "unknown",
		}
	}
	c.lastStationStatus.EmergencyStop = active
}

func (c *ControlService) SetTrackPower(ctx context.Context, user model.User, enabled bool) (err error) {
	operation := "track_power_off"
	if enabled {
		operation = "track_power_on"
	}
	ctx, finishLog := observability.BeginOperation(ctx, c.logger, "control", operation)
	defer func() { finishLog(metricResult(err)) }()
	defer func() { auditAction(ctx, c.store, "user", user.ID, operation, "track", "", metricResult(err)) }()
	if !enabled {
		start := time.Now()
		defer func() { c.observeSafetyResult(ctx, "track_power_off", start, err) }()
	}
	started := time.Now()
	if !Allowed(user.Role, PermissionDrive) {
		return ErrPermissionDenied
	}
	if !c.station.Capabilities().TrackPower {
		return station.ErrUnsupported
	}
	if !enabled && c.signals != nil {
		c.signals.ObserveStatus(station.Status{TrackPower: "unknown"})
	}
	epoch := c.currentSafetyEpoch()
	release, err := c.commands.acquire(ctx, !enabled)
	if err != nil {
		return err
	}
	defer release()
	if enabled && c.storageFault.Load() != 0 {
		return ErrStorageUnavailable
	}
	if !enabled {
		c.preemptOrdinaryCommands()
	} else if c.currentSafetyEpoch() != epoch {
		return ErrSafetyPreempted
	}
	if err := station.CheckCommandAllowed(c.station); err != nil {
		return err
	}
	if err := c.observeStationCommand(ctx, "track_power", func() error {
		if !enabled {
			c.observeSafetyDispatch("track_power_off", started)
		}
		return c.station.SetTrackPower(ctx, enabled)
	}); err != nil {
		if !enabled {
			c.updateOccupancyTrackPower(ctx, station.Status{TrackPower: "unknown"})
			if c.signals != nil {
				c.signals.ObserveStatus(station.Status{TrackPower: "unknown"})
			}
		}
		return err
	}

	// Keep the status-event deduplication cache aligned with commands issued
	// by TrainPilot. If the station later reports a different real state, the
	// corrective status event will still be emitted.
	c.rememberTrackPower(enabled)
	power := "off"
	if enabled {
		power = "on"
	}
	powerStatus := station.Status{TrackPower: power}
	if enabled && c.occupancy != nil && c.occupancy.stationDependsOnTrackPower(ctx, c.occupancyProviderID) {
		// A successful ON write is not proof that an electrical fault cleared.
		// Use the station's observed power/fault state before trusting detectors.
		if provider, ok := c.station.(station.StatusProvider); ok {
			observed, err := provider.Status(ctx)
			if err != nil || observed.Connectivity != station.Online {
				powerStatus.TrackPower = "unknown"
			} else {
				powerStatus = observed
			}
		}
	}
	c.updateOccupancyTrackPower(ctx, powerStatus)
	if c.signals != nil {
		if !enabled || powerStatus.Connectivity == station.Online {
			c.signals.ObserveStatus(powerStatus)
		}
	}
	if !enabled {
		c.metrics.SafetyStop("track_power_off")
	}
	_, _, wasEmergencyStop := c.safetySnapshot()
	if enabled {
		c.rememberEmergencyStop(false)
	}

	c.events.Publish(events.TrackPowerChanged, model.TrackPowerChanged{Enabled: enabled, UserID: &user.ID})
	if enabled && wasEmergencyStop {
		c.events.Publish(events.TrackEmergencyStop, model.TrackEmergencyStop{Active: false, UserID: &user.ID})
	}
	return nil
}

func (c *ControlService) StationStatus(ctx context.Context) (station.Status, error) {
	if provider, ok := c.station.(station.StatusProvider); ok {
		status, err := provider.Status(ctx)
		if err == nil {
			if c.signals != nil && !signalPowerUsable(status) {
				c.signals.ObserveStatus(status)
			}
			c.metrics.ObserveStationTransition("unknown", string(status.Connectivity))
			c.observeSafetyStatus(status)
			c.updateOccupancyProviderAvailability(status.Connectivity)
			c.updateOccupancyTrackPower(ctx, status)
			if c.signals != nil && signalPowerUsable(status) {
				c.signals.ObserveStatus(status)
			}
			_, _, status.EmergencyStop = c.safetySnapshot()
		}
		return status, err
	}
	known, on, emergencyStop := c.safetySnapshot()
	trackPower := "unknown"
	if known && on {
		trackPower = "on"
	} else if known {
		trackPower = "off"
	}
	connectivity := station.Degraded
	var lastSeen *time.Time
	if provider, ok := c.station.(station.HealthProvider); ok {
		health := provider.Health()
		connectivity = health.Connectivity
		lastSeen = health.LastSeen
	}
	status := station.Status{Connectivity: connectivity, LastSeen: lastSeen, TrackPower: trackPower, EmergencyStop: emergencyStop}
	if c.signals != nil {
		c.signals.ObserveStatus(status)
	}
	c.updateOccupancyProviderAvailability(connectivity)
	c.updateOccupancyTrackPower(ctx, status)
	return status, nil
}

func (c *ControlService) EmergencyStop(ctx context.Context, user model.User) (err error) {
	ctx, finishLog := observability.BeginOperation(ctx, c.logger, "control", "emergency_stop")
	defer func() { finishLog(metricResult(err)) }()
	if !Allowed(user.Role, PermissionDrive) {
		c.observeSafetyResult(ctx, "emergency_stop", time.Now(), ErrPermissionDenied)
		auditAction(ctx, c.store, "user", user.ID, "track.emergency_stop", "track", "", metricResult(ErrPermissionDenied))
		return ErrPermissionDenied
	}
	return c.dispatchEmergencyStop(ctx, user.ID)
}
func (c *ControlService) dispatchEmergencyStop(ctx context.Context, userID string) (err error) {
	metricStart := time.Now()
	defer func() { c.observeSafetyResult(ctx, "emergency_stop", metricStart, err) }()
	actor := "user"
	if userID == "" {
		actor = "system"
	}
	defer func() {
		auditAction(ctx, c.store, actor, userID, "track.emergency_stop", "track", "", metricResult(err))
	}()
	started := time.Now()
	if c.signals != nil {
		c.signals.SetEmergencyStop(true)
	}
	release, err := c.commands.acquire(ctx, true)
	if err != nil {
		return err
	}
	defer release()
	c.preemptOrdinaryCommands()
	if err := station.CheckCommandAllowed(c.station); err != nil {
		return err
	}
	if err := c.observeStationCommand(ctx, "emergency_stop", func() error {
		c.observeSafetyDispatch("emergency_stop", started)
		return c.station.EmergencyStop(ctx)
	}); err != nil {
		return err
	}

	c.rememberEmergencyStop(true)
	c.metrics.SafetyStop("emergency_stop")

	payload := model.TrackEmergencyStop{Active: true}
	if userID != "" {
		payload.UserID = &userID
	}
	c.events.Publish(events.TrackEmergencyStop, payload)
	return nil
}
func (c *ControlService) Acquire(ctx context.Context, user model.User, sess model.Session, locoID string) (lease model.ControlLease, err error) {
	ctx, finishLog := observability.BeginOperation(ctx, c.logger, "control", "acquire_lease")
	defer func() { finishLog(metricResult(err)) }()
	defer func() {
		auditAction(ctx, c.store, "user", user.ID, "lease.acquire", "locomotive", locoID, metricResult(err))
	}()
	defer func() {
		c.metrics.ObserveLeaseOperation("acquire", metricResult(err))
		if err == nil {
			c.metrics.AddActiveLeases(1)
		}
	}()
	if !Allowed(user.Role, PermissionDrive) {
		return model.ControlLease{}, ErrPermissionDenied
	}
	if c.storageFault.Load() != 0 {
		return model.ControlLease{}, ErrStorageUnavailable
	}
	if _, err := c.store.GetLocomotive(ctx, locoID); err != nil {
		return model.ControlLease{}, err
	}
	if c.storageFault.Load() != 0 {
		return model.ControlLease{}, ErrStorageUnavailable
	}
	now := c.clock.Now()
	lease = model.ControlLease{ID: newID(), LocomotiveID: locoID, UserID: user.ID, SessionID: sess.ID, State: model.LeaseActive, AcquiredAt: now, RenewedAt: now, ExpiresAt: now.Add(c.leaseTTL), HeartbeatMillis: c.leaseTTL.Milliseconds() / 3}
	if err := c.store.CreateLease(ctx, lease); err != nil {
		return model.ControlLease{}, err
	}
	c.events.Publish(events.LocomotiveControlAcquired, lease)
	return lease, nil
}
func (c *ControlService) Heartbeat(ctx context.Context, id string, sess model.Session) (lease model.ControlLease, err error) {
	ctx, finishLog := observability.BeginOperation(ctx, c.logger, "control", "heartbeat")
	defer func() { finishLog(metricResult(err)) }()
	defer func() { c.metrics.ObserveLeaseOperation("heartbeat", metricResult(err)) }()
	if c.storageFault.Load() != 0 {
		return model.ControlLease{}, ErrStorageUnavailable
	}
	now := c.clock.Now()
	if err := c.store.HeartbeatLease(ctx, id, sess.ID, now, now.Add(c.leaseTTL)); err != nil {
		return model.ControlLease{}, err
	}
	lease, err = c.store.GetLease(ctx, id)
	if err == nil {
		lease.HeartbeatMillis = c.leaseTTL.Milliseconds() / 3
	}
	return lease, err
}

func (c *ControlService) LeasesForSession(ctx context.Context, sess model.Session) ([]model.ControlLease, error) {
	leases, err := c.store.LiveLeasesForSession(ctx, sess.ID)
	if err != nil {
		return nil, err
	}
	for i := range leases {
		leases[i].HeartbeatMillis = c.leaseTTL.Milliseconds() / 3
	}
	return leases, nil
}

func (c *ControlService) LocomotiveControlStates(ctx context.Context, sess model.Session) ([]model.LocomotiveControlState, error) {
	leases, err := c.store.LiveLeases(ctx, c.clock.Now())
	if err != nil {
		return nil, err
	}
	states := make([]model.LocomotiveControlState, 0, len(leases))
	for _, lease := range leases {
		ownership := model.ControlOwnershipOther
		switch {
		case lease.SessionID == sess.ID:
			ownership = model.ControlOwnershipMine
		case lease.UserID == sess.UserID:
			ownership = model.ControlOwnershipSameUserOtherSession
		}
		expiresAt := lease.ExpiresAt
		states = append(states, model.LocomotiveControlState{
			LocomotiveID: lease.LocomotiveID,
			State:        lease.State,
			Ownership:    ownership,
			ExpiresAt:    &expiresAt,
			ReleaseAfter: lease.ReleaseAfter,
		})
	}
	return states, nil
}

func (c *ControlService) TakeoverLease(ctx context.Context, user model.User, currentSession model.Session, leaseID string) (lease model.ControlLease, err error) {
	ctx, finishLog := observability.BeginOperation(ctx, c.logger, "control", "takeover_lease")
	defer func() { finishLog(metricResult(err)) }()
	defer func() {
		auditAction(ctx, c.store, "user", user.ID, "lease.takeover", "lease", leaseID, metricResult(err))
	}()
	defer func() { c.metrics.ObserveLeaseOperation("takeover", metricResult(err)) }()
	if !Allowed(user.Role, PermissionDrive) {
		return model.ControlLease{}, ErrPermissionDenied
	}
	if c.storageFault.Load() != 0 {
		return model.ControlLease{}, ErrStorageUnavailable
	}
	lease, err = c.store.GetLease(ctx, leaseID)
	if err != nil {
		return model.ControlLease{}, err
	}
	now := c.clock.Now()
	if lease.State != model.LeaseActive || !lease.ExpiresAt.After(now) {
		return model.ControlLease{}, ErrLeaseNotActive
	}
	if lease.UserID != currentSession.UserID {
		return model.ControlLease{}, ErrLeaseOwnedByOtherUser
	}
	lease.HeartbeatMillis = c.leaseTTL.Milliseconds() / 3
	if lease.SessionID == currentSession.ID {
		return lease, nil
	}
	fromSessionID := lease.SessionID
	loco, err := c.store.GetLocomotive(ctx, lease.LocomotiveID)
	if err != nil {
		return model.ControlLease{}, err
	}

	releaseCommand, err := c.commands.acquire(ctx, true)
	if err != nil {
		return model.ControlLease{}, err
	}
	defer releaseCommand()

	current, err := c.store.GetLease(ctx, leaseID)
	if err != nil {
		return model.ControlLease{}, err
	}
	now = c.clock.Now()
	if current.State != model.LeaseActive || !current.ExpiresAt.After(now) {
		return model.ControlLease{}, ErrLeaseNotActive
	}
	if current.UserID != currentSession.UserID {
		return model.ControlLease{}, ErrLeaseOwnedByOtherUser
	}
	if current.SessionID == currentSession.ID {
		current.HeartbeatMillis = c.leaseTTL.Milliseconds() / 3
		return current, nil
	}
	if current.SessionID != fromSessionID {
		return model.ControlLease{}, ErrLeaseTakeoverConflict
	}

	c.preemptOrdinaryCommands()
	if err := c.stopMomentaryLocked(ctx, func(_ momentaryKey, held heldMomentaryFunction) bool { return held.LeaseID == leaseID }); err != nil {
		return model.ControlLease{}, err
	}
	if err := station.CheckCommandAllowed(c.station); err != nil {
		return model.ControlLease{}, err
	}
	direction := c.stopDirection(lease.LocomotiveID)
	if err := c.observeStationCommand(ctx, "throttle", func() error { return c.station.SetLocoSpeed(ctx, loco.DCCAddress, 0, direction) }); err != nil {
		return model.ControlLease{}, err
	}
	c.rememberLocoDirection(lease.LocomotiveID, direction)
	c.metrics.SafetyStop("takeover")

	renewedAt := c.clock.Now()
	transferred, err := c.store.TransferActiveLease(ctx, leaseID, currentSession.UserID, fromSessionID, currentSession.ID, renewedAt, renewedAt.Add(c.leaseTTL))
	if err != nil {
		if errors.Is(err, faults.ErrNotFound) {
			return model.ControlLease{}, ErrLeaseTakeoverConflict
		}
		return model.ControlLease{}, err
	}
	transferred.HeartbeatMillis = c.leaseTTL.Milliseconds() / 3
	c.events.Publish(events.LocomotiveControlTransferred, model.LocomotiveControlTransferred{
		LocomotiveID:  transferred.LocomotiveID,
		LeaseID:       transferred.ID,
		UserID:        transferred.UserID,
		FromSessionID: fromSessionID,
		ToSessionID:   transferred.SessionID,
		State:         transferred.State,
		RenewedAt:     transferred.RenewedAt,
		ExpiresAt:     transferred.ExpiresAt,
	})
	return transferred, nil
}

func (c *ControlService) Release(ctx context.Context, id string, sess model.Session) (err error) {
	ctx, finishLog := observability.BeginOperation(ctx, c.logger, "control", "release_lease")
	defer func() { finishLog(metricResult(err)) }()
	defer func() {
		auditAction(ctx, c.store, "user", sess.UserID, "lease.release", "lease", id, metricResult(err))
	}()
	defer func() { c.metrics.ObserveLeaseOperation("release", metricResult(err)) }()
	lease, err := c.store.GetLease(ctx, id)
	if err != nil {
		if ctx.Err() == nil && !errors.Is(err, faults.ErrNotFound) {
			return errors.Join(ErrStorageUnavailable, err, c.storageStop(ctx, err))
		}
		return err
	}
	if lease.SessionID != sess.ID {
		return ErrLeaseNotOwned
	}
	err = c.stopAndScheduleRelease(ctx, lease, "client_release")
	if errors.Is(err, ErrStorageUnavailable) {
		return errors.Join(err, c.storageStop(ctx, err))
	}
	return err
}
func (c *ControlService) Throttle(ctx context.Context, user model.User, sess model.Session, locoID, leaseID string, speed int, direction station.Direction) (err error) {
	operation := "throttle"
	if speed == 0 {
		operation = "locomotive_stop"
	}
	ctx, finishLog := observability.BeginOperation(ctx, c.logger, "control", operation)
	defer func() { finishLog(metricResult(err)) }()
	if speed == 0 {
		defer func() {
			auditAction(ctx, c.store, "user", user.ID, "locomotive.stop", "locomotive", locoID, metricResult(err))
		}()
	}
	if speed == 0 {
		start := time.Now()
		defer func() { c.observeSafetyResult(ctx, "locomotive_stop", start, err) }()
	}
	defer func() { c.metrics.ObserveControlCommand("throttle", metricResult(err)) }()
	if speed < 0 || speed > 100 {
		return invalid("speed must be between 0 and 100")
	}
	if !direction.Valid() {
		return invalid("direction must be forward or reverse")
	}
	loco, err := c.store.GetLocomotive(ctx, locoID)
	if err != nil {
		return err
	}
	if err := c.validateCommandLease(ctx, leaseID, locoID, sess.ID); err != nil {
		return err
	}
	safety := speed == 0
	epoch := c.currentSafetyEpoch()
	release, err := c.commands.acquire(ctx, safety)
	if err != nil {
		return err
	}
	defer release()
	if safety {
		c.preemptOrdinaryCommands()
	} else if c.currentSafetyEpoch() != epoch {
		return ErrSafetyPreempted
	}
	if err := station.CheckCommandAllowed(c.station); err != nil {
		return err
	}
	if !safety {
		if err := c.ensureTrackPowerKnown(ctx); err != nil {
			return err
		}
	}
	if err := c.checkDriveAllowed(safety); err != nil {
		return err
	}
	if err := c.admitLeaseCommand(ctx, leaseID, locoID, sess.ID, safety); err != nil {
		return err
	}
	if err := c.observeStationCommand(ctx, "throttle", func() error {
		return c.station.SetLocoSpeed(ctx, loco.DCCAddress, float64(speed)/100, direction)
	}); err != nil {
		return err
	}
	c.rememberLocoDirection(locoID, direction)
	c.events.Publish(events.LocomotiveSpeedChanged, model.LocomotiveSpeedChanged{LocomotiveID: locoID, Speed: speed, Direction: direction, UserID: user.ID})
	if safety {
		renewalErr := c.renewCommandLease(ctx, leaseID, locoID, sess.ID)
		c.metrics.ObserveLeaseOperation("heartbeat", metricResult(renewalErr))
		if renewalErr != nil {
			// The response and speed event describe the transmitted STOP.
			// Renewal failure leaves the existing deadline and sweep obligation.
			observability.LogOperation(ctx, c.logger, "control", "stop_lease_renewal", "result", metricResult(renewalErr), 0)
		}
	}
	return nil
}
func (c *ControlService) Function(ctx context.Context, sess model.Session, locoID, leaseID string, fn int, on bool) (err error) {
	operation := "function_off"
	if on {
		operation = "function_on"
	}
	ctx, finishLog := observability.BeginOperation(ctx, c.logger, "control", operation)
	defer func() { finishLog(metricResult(err)) }()
	if !on {
		defer func() {
			auditAction(ctx, c.store, "user", sess.UserID, "locomotive.function_off", "locomotive", locoID, metricResult(err))
		}()
	}
	defer func() { c.metrics.ObserveControlCommand("function", metricResult(err)) }()
	caps := c.station.Capabilities()
	if caps.Functions <= 0 {
		return invalid("station does not support locomotive functions")
	}
	if fn < 0 || fn > caps.MaxFunctionNumber {
		return invalid(fmt.Sprintf("function must be between 0 and %d", caps.MaxFunctionNumber))
	}
	loco, err := c.store.GetLocomotive(ctx, locoID)
	if err != nil {
		return err
	}
	if err := c.validateCommandLease(ctx, leaseID, locoID, sess.ID); err != nil {
		return err
	}
	momentary := loco.IsMomentary(fn)
	safety := momentary && !on
	if safety {
		start := time.Now()
		defer func() { c.observeSafetyResult(ctx, "function_off", start, err) }()
	}
	c.momentaryMu.Lock()
	generation := c.clientGenerations[sess.ID]
	c.momentaryMu.Unlock()
	epoch := c.currentSafetyEpoch()
	release, err := c.commands.acquire(ctx, safety)
	if err != nil {
		return err
	}
	defer release()
	if safety {
		c.preemptOrdinaryCommands()
	} else if c.currentSafetyEpoch() != epoch {
		return ErrSafetyPreempted
	}
	if momentary && on {
		c.momentaryMu.Lock()
		connections, known := c.clientConnections[sess.ID]
		currentGeneration := c.clientGenerations[sess.ID]
		c.momentaryMu.Unlock()
		if (known && connections == 0) || currentGeneration != generation {
			return invalid("momentary function requires reconnecting the client event stream")
		}
		if active, err := c.momentarySessionActive(ctx, sess.ID); err != nil {
			return err
		} else if !active {
			return ErrInvalidAccessToken
		}
	}
	if safety {
		key := momentaryKey{LocomotiveID: locoID, Number: fn}
		c.momentaryMu.Lock()
		if held, ok := c.momentary[key]; ok && held.LeaseID == leaseID && held.SessionID == sess.ID {
			held.PendingOff = true
			c.momentary[key] = held
		}
		c.momentaryMu.Unlock()
	}
	if err := station.CheckCommandAllowed(c.station); err != nil {
		return err
	}
	if !safety {
		if err := c.ensureTrackPowerKnown(ctx); err != nil {
			return err
		}
		if err := c.checkDriveAllowed(false); err != nil {
			return err
		}
	}
	if err := c.admitLeaseCommand(ctx, leaseID, locoID, sess.ID, safety); err != nil {
		return err
	}
	key := momentaryKey{LocomotiveID: locoID, Number: fn}
	if momentary && on {
		if err := c.store.RequireFunctionOff(ctx, leaseID, loco.DCCAddress, fn); err != nil {
			return err
		}
	}
	if momentary {
		// A failed write may still have reached the station. Retain the
		// obligation to send OFF until a later write succeeds.
		c.momentaryMu.Lock()
		c.momentary[key] = heldMomentaryFunction{LeaseID: leaseID, SessionID: sess.ID, Address: loco.DCCAddress, PendingOff: true}
		c.momentaryMu.Unlock()
	}
	if err := c.observeStationCommand(ctx, "function", func() error { return c.station.SetLocoFunction(ctx, loco.DCCAddress, fn, on) }); err != nil {
		return err
	}
	if safety {
		if err := c.renewCommandLease(ctx, leaseID, locoID, sess.ID); err != nil {
			return err
		}
	}
	if momentary && !on {
		if err := c.store.CompleteFunctionOff(ctx, leaseID, fn); err != nil {
			return err
		}
	}
	if momentary {
		c.momentaryMu.Lock()
		if on {
			c.momentary[key] = heldMomentaryFunction{LeaseID: leaseID, SessionID: sess.ID, Address: loco.DCCAddress}
		} else {
			delete(c.momentary, key)
		}
		c.momentaryMu.Unlock()
	}
	c.events.Publish(events.LocomotiveFunctionChanged, model.LocomotiveFunctionChanged{LocomotiveID: locoID, Function: fn, Enabled: on})
	return nil
}

const storageTimeoutBudget = 2 * time.Second

// Brief contention inhibits driving immediately. A continuous deadline
// failure must cross the budget before an emergency stop is required.
// Other storage errors establish an immediate loss of the inventory.
func (c *ControlService) storageStop(ctx context.Context, cause error) error {
	c.faultMu.Lock()
	defer c.faultMu.Unlock()
	now := c.clock.Now()
	c.metrics.SetStorageInhibited(true)
	if c.storageFault.Add(1) == 1 {
		c.faultSince = now
		observability.LogOperation(ctx, c.logger, "control", "lease_inventory", "result", "storage_unavailable", 0)
	}
	if !errors.Is(cause, context.DeadlineExceeded) || now.Sub(c.faultSince) >= storageTimeoutBudget {
		c.faultStopRequired = true
	}
	if !c.faultStopRequired || c.faultStopSent {
		return nil
	}
	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	started := time.Now()
	err := c.dispatchEmergencyStop(stopCtx, "")
	c.observeSafetyResult(ctx, "storage_stop", started, err)
	c.metrics.ObserveLeaseOperation("storage_stop", metricResult(err))
	c.faultStopSent = err == nil
	return err
}

func (c *ControlService) clearStorageFaultLocked(ctx context.Context, generation uint64) bool {
	if !c.storageFault.CompareAndSwap(generation, 0) {
		return false
	}
	c.faultStopSent = false
	c.faultStopRequired = false
	c.faultSince = time.Time{}
	c.metrics.SetStorageInhibited(false)
	observability.LogOperation(ctx, c.logger, "control", "lease_inventory", "result", "reconciled", 0)
	return true
}

func (c *ControlService) Sweep(ctx context.Context) (result error) {
	started := time.Now()
	if c.logger != nil {
		ctx = observability.EnsureOperation(ctx)
	}
	defer func() {
		if result != nil {
			observability.LogOperation(ctx, c.logger, "control", "sweep", "result", metricResult(result), time.Since(started))
		}
	}()
	c.sweepMu.Lock()
	defer c.sweepMu.Unlock()
	defer func() { c.metrics.ObserveLeaseOperation("sweep", metricResult(result)) }()
	now := c.clock.Now()
	generation := c.storageFault.Load()
	probe, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	leases, err := c.store.LiveLeases(probe, now)
	cancel()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	c.inventoryAvailable.Store(err == nil)
	if err != nil {
		c.metrics.SetStopInventory(false, 0, 0)
	} else {
		pending, grace := 0, 0
		for _, lease := range leases {
			if lease.State == model.LeaseStopping {
				if lease.ReleaseAfter == nil {
					pending++
				} else {
					grace++
				}
			} else if !lease.ExpiresAt.After(now) {
				pending++
			}
		}
		c.metrics.SetStopInventory(true, pending, grace)
	}
	if err != nil {
		stopErr := c.storageStop(ctx, err)
		c.faultMu.Lock()
		required := c.faultStopRequired
		c.faultMu.Unlock()
		if !required {
			return errors.Join(ErrStorageUnavailable, err, stopErr)
		}
		// Release known momentaries even if SQLite cannot record the OFF.
		offCtx, end := context.WithTimeout(ctx, 2*time.Second)
		defer end()
		release, gateErr := c.commands.acquire(offCtx, true)
		if gateErr == nil {
			gateErr = c.stopMomentaryLocked(offCtx, func(momentaryKey, heldMomentaryFunction) bool { return true })
			release()
		}
		return errors.Join(ErrStorageUnavailable, err, stopErr, gateErr)
	}
	if generation != 0 {
		c.faultMu.Lock()
		required, sent := c.faultStopRequired, c.faultStopSent
		c.faultMu.Unlock()
		if required && !sent {
			return errors.Join(ErrStorageUnavailable, c.storageStop(ctx, ErrStorageUnavailable))
		}
	}
	result = c.sweepMomentaryFunctions(ctx)
	if errors.Is(result, ErrStorageUnavailable) {
		return errors.Join(result, c.storageStop(ctx, result))
	}
	// A readable inventory and its momentary dependencies clear a transient
	// timeout without expiring otherwise valid leases.
	c.faultMu.Lock()
	if c.storageFault.Load() != generation {
		c.faultMu.Unlock()
		return errors.Join(result, ErrStorageUnavailable)
	}
	if generation != 0 && !c.faultStopRequired && c.clearStorageFaultLocked(ctx, generation) {
		generation = 0
	}
	c.faultMu.Unlock()
	planner := leaseSweepPlanner{now: now, storageRecovery: generation != 0}
	for _, l := range leases {
		decision := planner.decide(l)
		switch decision.action {
		case leaseSweepWait:
			continue
		case leaseSweepStop:
			err := c.stopAndScheduleRelease(ctx, l, decision.reason)
			c.metrics.ObserveLeaseOperation("expire", metricResult(err))
			if err != nil && !errors.Is(err, faults.ErrNotFound) {
				result = errors.Join(result, err)
			}
			continue
		case leaseSweepRetryStop:
			err := c.sendLeaseStop(ctx, l, decision.reason)
			c.metrics.ObserveLeaseOperation("stop_retry", metricResult(err))
			if err != nil {
				result = errors.Join(result, err)
			}
			continue
		}
		if err := c.stopLeaseMomentaryFunctions(ctx, l.ID); err != nil {
			result = errors.Join(result, err)
			continue
		}
		if err := c.store.ReleaseLeaseAt(ctx, l.ID, "", l.ReleaseReason, c.clock.Now()); err == nil {
			c.metrics.AddActiveLeases(-1)
			if l.ReleaseReason == "heartbeat_timeout" {
				delay := c.clock.Now().Sub(l.ExpiresAt)
				if delay < 0 {
					delay = 0
				}
				c.metrics.ObserveLeaseStop("release", delay)
			}
			c.events.Publish(events.LocomotiveControlReleased, l)
		} else if !errors.Is(err, faults.ErrNotFound) {
			result = errors.Join(result, ErrStorageUnavailable, err)
		}
	}
	if errors.Is(result, ErrStorageUnavailable) {
		return errors.Join(result, c.storageStop(ctx, result))
	}
	if generation != 0 && result == nil {
		c.faultMu.Lock()
		c.clearStorageFaultLocked(ctx, generation)
		c.faultMu.Unlock()
	}
	return result
}
func (c *ControlService) stopAndScheduleRelease(ctx context.Context, l model.ControlLease, reason string) error {
	if err := c.store.BeginLeaseStop(ctx, l, reason); err != nil {
		if errors.Is(err, faults.ErrNotFound) || ctx.Err() != nil {
			return err
		}
		return errors.Join(ErrStorageUnavailable, err)
	}
	return c.sendLeaseStop(ctx, l, reason)
}
func (c *ControlService) sendLeaseStop(ctx context.Context, l model.ControlLease, reason string) (err error) {
	metricStart := time.Now()
	attempted := true
	defer func() {
		if attempted {
			c.observeSafetyResult(ctx, "lease_stop", metricStart, err)
		}
	}()

	actor, actorID := "system", ""
	if reason == "client_release" {
		actor, actorID = "user", l.UserID
	}
	defer func() {
		c.store.QueueAudit(ctx, persistence.AuditEvent{ActorType: actor, ActorID: actorID, Action: "lease.stop", TargetType: "locomotive", TargetID: l.LocomotiveID, Details: map[string]any{"result": metricResult(err), "reason": reason}})
	}()
	release, err := c.commands.acquire(ctx, true)
	if err != nil {
		return fmt.Errorf("stop command failed: %w", err)
	}
	defer release()
	current, err := c.store.GetLease(ctx, l.ID)
	if err != nil {
		return errors.Join(ErrStorageUnavailable, err)
	}
	if current.State != model.LeaseStopping || current.ReleaseAfter != nil {
		attempted = false
		return nil
	}
	loco, err := c.store.GetLocomotive(ctx, l.LocomotiveID)
	if err != nil {
		return errors.Join(ErrStorageUnavailable, err)
	}
	c.preemptOrdinaryCommands()
	functionErr := c.stopMomentaryLocked(ctx, func(_ momentaryKey, held heldMomentaryFunction) bool { return held.LeaseID == l.ID })
	if err := station.CheckCommandAllowed(c.station); err != nil {
		return fmt.Errorf("stop command failed: %w", err)
	}
	direction := c.stopDirection(l.LocomotiveID)
	if err := c.observeStationCommand(ctx, "throttle", func() error { return c.station.SetLocoSpeed(ctx, loco.DCCAddress, 0, direction) }); err != nil {
		return fmt.Errorf("stop command failed: %w", err)
	}
	c.rememberLocoDirection(l.LocomotiveID, direction)
	releaseAt := c.clock.Now().Add(c.stopGrace)
	if err := c.store.RecordLeaseStop(ctx, l.ID, releaseAt); err != nil {
		return errors.Join(ErrStorageUnavailable, err)
	}
	if functionErr != nil {
		return fmt.Errorf("stop momentary functions: %w", functionErr)
	}
	c.metrics.SafetyStop(reason)
	if reason == "heartbeat_timeout" {
		delay := c.clock.Now().Sub(l.ExpiresAt)
		if delay < 0 {
			delay = 0
		}
		c.metrics.ObserveLeaseStop("stop", delay)
	}
	c.events.Publish(events.LocomotiveControlExpired, model.LocomotiveControlExpired{LeaseID: l.ID, LocomotiveID: l.LocomotiveID, Reason: reason, ReleaseAfter: releaseAt})
	return nil
}

func (c *ControlService) observeStationCommand(ctx context.Context, operation string, command func() error) error {
	_, finish := observability.BeginOperation(ctx, c.logger, "station", operation)
	started := time.Now()
	err := command()
	c.metrics.ObserveStationCommand(operation, err, time.Since(started))
	finish(metricResult(err))
	return err
}
