package store

import (
	"context"
	"errors"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/sqlite"
)

type SignalRoutingSnapshot struct {
	Definitions map[string]model.RouteDefinition
	Routes      map[string]model.Route
	Turnouts    map[string]model.Turnout
}

// Route definitions, reservations and observed turnout states share one read
// transaction. Signal calculations never query the database under their mutex.
func (s *Store) SignalRoutingSnapshot(ctx context.Context) (SignalRoutingSnapshot, error) {
	s.routingMu.RLock()
	defer s.routingMu.RUnlock()
	return s.signalRoutingSnapshot(ctx)
}

// The read lease fences route/turnout mutations through the final opening
// write. The database transaction ends before transport I/O starts. Restrictive
// and emergency commands do not acquire this lease and can still preempt I/O.
func (s *Store) WithSignalRoutingSnapshot(ctx context.Context, use func(context.Context, SignalRoutingSnapshot) error) error {
	s.routingMu.RLock()
	defer s.routingMu.RUnlock()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.routingLeaseMu.Lock()
	if s.routingWriters > 0 {
		s.routingLeaseMu.Unlock()
		return errors.New("signal routing mutation pending")
	}
	if s.routingLeases == nil {
		s.routingLeases = map[uint64]context.CancelFunc{}
	}
	s.routingLeaseID++
	id := s.routingLeaseID
	s.routingLeases[id] = cancel
	s.routingLeaseMu.Unlock()
	defer func() { s.routingLeaseMu.Lock(); delete(s.routingLeases, id); s.routingLeaseMu.Unlock() }()
	if err := ctx.Err(); err != nil {
		return err
	}
	snapshot, err := s.signalRoutingSnapshot(ctx)
	if err != nil {
		return err
	}
	return use(ctx, snapshot)
}

// Cancel admitted openings before waiting for their bounded transport writes.
// A pending mutation also fences readers admitted just before its write lock.
func (s *Store) lockSignalRoutingMutation() func() {
	s.routingLeaseMu.Lock()
	s.routingWriters++
	for _, cancel := range s.routingLeases {
		cancel()
	}
	s.routingLeaseMu.Unlock()
	s.routingMu.Lock()
	return func() {
		s.routingMu.Unlock()
		s.routingLeaseMu.Lock()
		s.routingWriters--
		s.routingLeaseMu.Unlock()
	}
}

func (s *Store) signalRoutingSnapshot(ctx context.Context) (SignalRoutingSnapshot, error) {
	result := SignalRoutingSnapshot{Definitions: map[string]model.RouteDefinition{}, Routes: map[string]model.Route{}, Turnouts: map[string]model.Turnout{}}
	err := s.DB.WithTransaction(ctx, func(tx *sqlite.Tx) error {
		defs, err := readRouteDefinitions(ctx, tx)
		if err != nil {
			return err
		}
		for _, d := range defs {
			result.Definitions[d.ID] = d
		}
		rows, err := tx.QueryContext(ctx, `SELECT id,state,reserved_by_session FROM routes`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var r model.Route
			if err := rows.Scan(&r.ID, &r.State, &r.ReservedBySession); err != nil {
				rows.Close()
				return err
			}
			result.Routes[r.ID] = r
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		rows, err = tx.QueryContext(ctx, `SELECT id,desired_position,reported_position,pending,reported_status,quality,command_status FROM turnouts`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var t model.Turnout
			if err := rows.Scan(&t.ID, &t.DesiredPosition, &t.ReportedPosition, &t.Pending, &t.ReportedStatus, &t.Quality, &t.CommandStatus); err != nil {
				return err
			}
			result.Turnouts[t.ID] = t
		}
		return rows.Err()
	})
	return result, err
}
