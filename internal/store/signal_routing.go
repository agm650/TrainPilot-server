package store

import (
	"context"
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
	return s.signalRoutingSnapshot(ctx)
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
