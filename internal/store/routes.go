package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
)

func (s *Store) ListRoutes(ctx context.Context) (out []model.Route, err error) {
	started := time.Now()
	defer func() { s.observe(ctx, "list_routes", started, err) }()
	rows, err := s.DB.QueryContext(ctx, `SELECT id,name,state,reserved_by_session FROM routes ORDER BY name,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r model.Route
		if err := rows.Scan(&r.ID, &r.Name, &r.State, &r.ReservedBySession); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	err = rows.Err()
	return out, err
}
func (s *Store) GetRoute(ctx context.Context, id string) (model.Route, error) {
	var r model.Route
	err := s.DB.QueryRowContext(ctx, `SELECT id,name,state,reserved_by_session FROM routes WHERE id=?`, id).Scan(&r.ID, &r.Name, &r.State, &r.ReservedBySession)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}
func (s *Store) RouteBlocksOccupied(ctx context.Context, id string) (bool, error) {
	var count int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM route_blocks rb JOIN blocks b ON b.id=rb.block_id WHERE rb.route_id=? AND b.occupied=1`, id).Scan(&count)
	return count > 0, err
}
func (s *Store) RouteBlockIDs(ctx context.Context, id string) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT block_id FROM route_blocks WHERE route_id=? ORDER BY block_id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var blockID string
		if err := rows.Scan(&blockID); err != nil {
			return nil, err
		}
		ids = append(ids, blockID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		if _, err := s.GetRoute(ctx, id); err != nil {
			return nil, err
		}
	}
	return ids, nil
}

const routeConflictPredicate = `EXISTS (
 SELECT 1 FROM routes other WHERE other.id<>routes.id AND other.state IN ('reserved','active') AND (
 EXISTS(SELECT 1 FROM route_conflicts c WHERE (c.route_id=routes.id AND c.conflict_route_id=other.id) OR (c.route_id=other.id AND c.conflict_route_id=routes.id))
 OR EXISTS(SELECT 1 FROM route_blocks a JOIN route_blocks b ON a.block_id=b.block_id WHERE a.route_id=routes.id AND b.route_id=other.id)
 OR EXISTS(SELECT 1 FROM route_turnouts a JOIN route_turnouts b ON a.turnout_id=b.turnout_id WHERE a.route_id=routes.id AND b.route_id=other.id)
 ))`

func (s *Store) RouteHasActiveConflict(ctx context.Context, id string) (bool, error) {
	var conflict bool
	err := s.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM routes WHERE id=? AND `+routeConflictPredicate+`)`, id).Scan(&conflict)
	return conflict, err
}

func (s *Store) ValidateRouteActivation(ctx context.Context, id, sessionID string) error {
	var state, reservedBySession string
	var conflict int
	err := s.DB.QueryRowContext(ctx, `SELECT state,reserved_by_session,`+routeConflictPredicate+` FROM routes WHERE id=?`, id).Scan(&state, &reservedBySession, &conflict)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if state != "reserved" || reservedBySession != sessionID {
		return ErrNotFound
	}
	if conflict != 0 {
		return ErrRouteConflict
	}
	return nil
}
func (s *Store) ReserveRoute(ctx context.Context, id, sessionID string) (err error) {
	return s.ReserveRouteWithAdmission(ctx, id, sessionID, func(write func() error) error { return write() })
}

func (s *Store) ReserveRouteWithAdmission(ctx context.Context, id, sessionID string, admit func(write func() error) error) (err error) {
	unlockRouting := s.lockSignalRoutingMutation()
	defer unlockRouting()
	started := time.Now()
	defer func() { s.observe(ctx, "reserve_route", started, err) }()
	return admit(func() error {
		res, err := s.DB.ExecContext(ctx, `UPDATE routes SET state='reserved',reserved_by_session=? WHERE id=? AND state='idle' AND NOT EXISTS(SELECT 1 FROM route_turnouts rt JOIN turnouts t ON t.id=rt.turnout_id WHERE rt.route_id=routes.id AND t.pending=1) AND NOT `+routeConflictPredicate, sessionID, id)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			err = ErrConflict
			return err
		}
		return nil
	})
}
func (s *Store) ActivateRoute(ctx context.Context, id, sessionID string) (err error) {
	return s.ActivateRouteWithAdmission(ctx, id, sessionID, func(write func() error) error { return write() })
}

func (s *Store) ActivateRouteWithAdmission(ctx context.Context, id, sessionID string, admit func(write func() error) error) (err error) {
	unlockRouting := s.lockSignalRoutingMutation()
	defer unlockRouting()
	started := time.Now()
	defer func() { s.observe(ctx, "activate_route", started, err) }()
	return admit(func() error {
		res, err := s.DB.ExecContext(ctx, `UPDATE routes SET state='active' WHERE id=? AND state='reserved' AND reserved_by_session=? AND NOT EXISTS(SELECT 1 FROM route_turnouts rt JOIN turnouts t ON t.id=rt.turnout_id WHERE rt.route_id=routes.id AND t.pending=1) AND NOT `+routeConflictPredicate, id, sessionID)
		if err != nil {
			return err
		}
		err = requireAffected(res)
		return err
	})
}
func (s *Store) ReleaseRoute(ctx context.Context, id, sessionID string) (err error) {
	unlockRouting := s.lockSignalRoutingMutation()
	defer unlockRouting()
	started := time.Now()
	defer func() { s.observe(ctx, "release_route", started, err) }()
	res, err := s.DB.ExecContext(ctx, `UPDATE routes SET state='idle',reserved_by_session='' WHERE id=? AND reserved_by_session=?`, id, sessionID)
	if err != nil {
		return err
	}
	err = requireAffected(res)
	return err
}
func (s *Store) RouteTurnoutRequirements(ctx context.Context, id string) (map[string]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT turnout_id,required_state FROM route_turnouts WHERE route_id=?`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var tid, state string
		if err := rows.Scan(&tid, &state); err != nil {
			return nil, err
		}
		out[tid] = state
	}
	return out, rows.Err()
}
