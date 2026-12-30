package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/sqlite"
)

type initializationReader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func readTurnoutInitialization(ctx context.Context, db initializationReader, id string) ([]model.TurnoutInitializationStep, error) {
	rows, err := db.QueryContext(ctx, `SELECT steps_json FROM turnout_initialization WHERE turnout_id=?`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, rows.Err()
	}
	var data string
	if err := rows.Scan(&data); err != nil {
		return nil, err
	}
	var steps []model.TurnoutInitializationStep
	err = json.Unmarshal([]byte(data), &steps)
	if len(steps) == 0 {
		steps = nil
	}
	return steps, err
}

func preserveTurnoutInitializations(ctx context.Context, tx *sqlite.Tx, turnouts []model.Turnout) error {
	for i := range turnouts {
		if turnouts[i].InitializationSequence == nil {
			steps, err := readTurnoutInitialization(ctx, tx, turnouts[i].ID)
			if err != nil {
				return err
			}
			turnouts[i].InitializationSequence = steps
		}
		if err := model.ValidateTurnout(turnouts[i]); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) BeginTurnoutInitialization(ctx context.Context, expected model.Turnout, target string) (err error) {
	started := time.Now()
	defer func() { s.observe(ctx, "begin_turnout_initialization", started, err) }()
	unlock := s.lockSignalRoutingMutation()
	defer unlock()
	return s.DB.WithTransaction(ctx, func(tx *sqlite.Tx) error {
		current, err := readCommandTurnout(ctx, tx, expected.ID)
		if err != nil {
			return err
		}
		if current.Pending || !TurnoutCommandDefinitionEqual(current, expected) {
			return ErrConflict
		}
		locked, err := hasRows(ctx, tx, `SELECT 1 FROM route_turnouts rt JOIN routes r ON r.id=rt.route_id WHERE rt.turnout_id=? AND r.state IN ('reserved','active') LIMIT 1`, expected.ID)
		if err != nil {
			return err
		}
		if locked {
			return fmt.Errorf("%w: turnout belongs to an established route", ErrRouteConflict)
		}
		res, err := tx.ExecContext(ctx, `UPDATE turnouts SET desired_position=?,desired_state=?,pending=1,command_status='pending' WHERE id=?`, target, legacyState(target), expected.ID)
		if err != nil {
			return err
		}
		return requireAffected(res)
	})
}

func hasRows(ctx context.Context, reader signalReader, query string, args ...any) (bool, error) {
	rows, err := reader.QueryContext(ctx, query, args...)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	found := rows.Next()
	return found, rows.Err()
}
