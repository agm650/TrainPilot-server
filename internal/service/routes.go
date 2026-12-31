package service

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"

	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/observability"
	"github.com/agm650/TrainPilot-server/internal/persistence/faults"
)

type RouteService struct {
	logger  *slog.Logger
	store   RouteRepository
	railway *RailwayService
	events  *events.Bus
	metrics *observability.Metrics
}

var ErrRouteOccupied = faults.ErrRouteOccupied
var ErrRouteOccupancyUnknown = faults.ErrRouteOccupancyUnknown
var ErrRouteConflict = faults.ErrRouteConflict

func (r *RouteService) SetLogger(logger *slog.Logger)             { r.logger = logger }
func (r *RouteService) SetMetrics(metrics *observability.Metrics) { r.metrics = metrics }

func NewRouteService(s RouteRepository, r *RailwayService, b *events.Bus) *RouteService {
	return &RouteService{store: s, railway: r, events: b}
}
func (r *RouteService) List(ctx context.Context) ([]model.Route, error) {
	return r.store.ListRoutes(ctx)
}
func (r *RouteService) Reserve(ctx context.Context, user model.User, sess model.Session, id string) (err error) {
	ctx, finishLog := observability.BeginOperation(ctx, r.logger, "routes", "reserve")
	defer func() { finishLog(routeMetricResult(err)) }()
	defer func() {
		auditAction(ctx, r.store, "user", user.ID, "route.reserve", "route", id, routeMetricResult(err))
	}()
	result := ""
	defer func() {
		if result == "" {
			result = routeMetricResult(err)
		}
		r.metrics.ObserveRoute("reserve", result)
	}()
	if !Allowed(user.Role, PermissionDispatch) {
		return ErrPermissionDenied
	}
	if err := r.validateRouteOccupancy(ctx, id); err != nil {
		result = routeMetricResult(err)
		return err
	}
	conflict, err := r.store.RouteHasActiveConflict(ctx, id)
	if err != nil {
		return err
	}
	if conflict {
		result = "conflict"
		return faults.ErrConflict
	}
	return r.railway.coordinator.MutateRouting(func() error {
		return r.store.ReserveRouteWithAdmission(ctx, id, sess.ID, r.admission(ctx, id, events.RouteReserved, model.RouteReserved{RouteID: id, SessionID: sess.ID}))
	})
}
func (r *RouteService) Activate(ctx context.Context, user model.User, sess model.Session, id string) (err error) {
	ctx, finishLog := observability.BeginOperation(ctx, r.logger, "routes", "activate")
	defer func() { finishLog(routeMetricResult(err)) }()
	defer func() {
		auditAction(ctx, r.store, "user", user.ID, "route.activate", "route", id, routeMetricResult(err))
	}()
	defer func() {
		result := routeMetricResult(err)
		r.metrics.ObserveRoute("activate", result)

	}()
	if !Allowed(user.Role, PermissionDispatch) {
		return ErrPermissionDenied
	}
	if err := r.store.ValidateRouteActivation(ctx, id, sess.ID); err != nil {
		return err
	}
	if err := r.validateRouteOccupancy(ctx, id); err != nil {
		return err
	}
	requirements, err := r.store.RouteTurnoutRequirements(ctx, id)
	if err != nil {
		return err
	}
	// The route models independent turnout requirements. Use a stable ID
	// order while each turnout retains its own safe endpoint sequence.
	for _, turnout := range slices.Sorted(maps.Keys(requirements)) {
		if err := r.railway.SetTurnout(ctx, user, turnout, requirements[turnout]); err != nil {
			return err
		}
	}
	return r.railway.coordinator.MutateRouting(func() error {
		return r.store.ActivateRouteWithAdmission(ctx, id, sess.ID, r.admission(ctx, id, events.RouteActivated, model.RouteChanged{RouteID: id}))
	})
}

// The store acquires the routing writer before entering this callback. No
// turnout command or wait for an opening signal holds the occupancy guard.
func (r *RouteService) admission(ctx context.Context, id, event string, payload any) func(func() error) error {
	return func(write func() error) error {
		occ := r.railway.OccupancyService()
		occ.updateMu.Lock()
		defer occ.updateMu.Unlock()
		if err := r.validateRouteOccupancy(ctx, id); err != nil {
			return err
		}
		if err := write(); err != nil {
			return err
		}
		r.events.Publish(event, payload)
		return nil
	}
}

func (r *RouteService) validateRouteOccupancy(ctx context.Context, routeID string) error {
	blockIDs, err := r.store.RouteBlockIDs(ctx, routeID)
	if err != nil {
		return err
	}
	occ := r.railway.OccupancyService()
	configs, err := occ.resolvedMappings(ctx)
	if err != nil {
		return err
	}
	occ.mu.RLock()
	defer occ.mu.RUnlock()
	now := occ.clock.Now().UTC()
	unknown := false
	for _, id := range blockIDs {
		block, _ := aggregateBlock(id, configs, occ.observations, occ.availability, now, occ.trackPowerAvailable)
		switch block.State {
		case model.OccupancyOccupied:
			return fmt.Errorf("route block %q is occupied: %w", id, ErrRouteOccupied)
		case model.OccupancyFree:
		default:
			unknown = true
		}
	}
	if unknown {
		return ErrRouteOccupancyUnknown
	}
	return nil
}
func (r *RouteService) Release(ctx context.Context, sess model.Session, id string) (err error) {
	ctx, finishLog := observability.BeginOperation(ctx, r.logger, "routes", "release")
	defer func() { finishLog(routeMetricResult(err)) }()
	defer func() {
		auditAction(ctx, r.store, "user", sess.UserID, "route.release", "route", id, routeMetricResult(err))
	}()
	defer func() { r.metrics.ObserveRoute("release", routeMetricResult(err)) }()
	if err := r.railway.coordinator.MutateRouting(func() error { return r.store.ReleaseRoute(ctx, id, sess.ID) }); err != nil {
		return err
	}
	r.events.Publish(events.RouteReleased, model.RouteChanged{RouteID: id})
	return nil
}
