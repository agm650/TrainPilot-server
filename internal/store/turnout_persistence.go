package store

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/sqlite"
)

func validateTurnoutAddressOwnership(turnouts []model.Turnout) error {
	owners := make(map[int]string)
	for _, turnout := range turnouts {
		for _, endpoint := range turnout.Endpoints {
			if owner, exists := owners[endpoint.LinearAddress]; exists && owner != turnout.ID {
				return fmt.Errorf("%w: linear address %d is assigned to turnouts %q and %q", ErrAccessoryAddressConflict, endpoint.LinearAddress, owner, turnout.ID)
			}
			owners[endpoint.LinearAddress] = turnout.ID
		}
	}
	return nil
}

func rejectPendingTurnoutConfiguration(ctx context.Context, tx *sqlite.Tx, turnouts []model.Turnout, replace bool) error {
	updated := make(map[string]bool, len(turnouts))
	for _, turnout := range turnouts {
		updated[turnout.ID] = true
	}
	rows, err := tx.QueryContext(ctx, `SELECT id FROM turnouts WHERE pending<>0 ORDER BY id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		if replace || updated[id] {
			return fmt.Errorf("%w: turnout %q", ErrTurnoutConfigurationPending, id)
		}
	}
	return rows.Err()
}

func rejectExistingTurnoutAddressConflicts(ctx context.Context, tx *sqlite.Tx, turnouts []model.Turnout) error {
	replaced := make(map[string]bool, len(turnouts))
	for _, turnout := range turnouts {
		replaced[turnout.ID] = true
	}
	owners := make(map[int]string)
	rows, err := tx.QueryContext(ctx, `SELECT turnout_id,linear_address FROM turnout_endpoints ORDER BY linear_address,turnout_id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var owner string
		var address int
		if err := rows.Scan(&owner, &address); err != nil {
			return err
		}
		if replaced[owner] {
			continue
		}
		if previous, exists := owners[address]; exists && previous != owner {
			return fmt.Errorf("%w: linear address %d is assigned to turnouts %q and %q", ErrAccessoryAddressConflict, address, previous, owner)
		}
		owners[address] = owner
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, turnout := range turnouts {
		for _, endpoint := range turnout.Endpoints {
			if owner, exists := owners[endpoint.LinearAddress]; exists && owner != turnout.ID {
				return fmt.Errorf("%w: linear address %d is assigned to turnouts %q and %q", ErrAccessoryAddressConflict, endpoint.LinearAddress, owner, turnout.ID)
			}
			owners[endpoint.LinearAddress] = turnout.ID
		}
	}
	return nil
}

func upsertTurnout(ctx context.Context, tx *sqlite.Tx, turnout model.Turnout) error {
	legacyAddress := turnout.Endpoints[0].LinearAddress
	legacyDesired := legacyState(turnout.DesiredPosition)
	legacyReported := legacyState(turnout.ReportedPosition)
	if _, err := tx.ExecContext(ctx, `INSERT INTO turnouts(id,name,dcc_address,desired_state,reported_state,kind,desired_position,reported_position,pending,reported_status,quality,command_status) VALUES(?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,dcc_address=excluded.dcc_address,desired_state=excluded.desired_state,reported_state=excluded.reported_state,kind=excluded.kind,desired_position=excluded.desired_position,reported_position=excluded.reported_position,pending=excluded.pending,reported_status=excluded.reported_status,quality=excluded.quality,command_status=excluded.command_status`, turnout.ID, turnout.Name, legacyAddress, legacyDesired, legacyReported, turnout.Kind, turnout.DesiredPosition, turnout.ReportedPosition, boolInt(turnout.Pending), turnout.ReportedStatus, turnout.Quality, turnout.CommandStatus); err != nil {
		return fmt.Errorf("store turnout %q: %w", turnout.ID, err)
	}
	for _, query := range []string{
		`DELETE FROM turnout_position_endpoints WHERE turnout_id=?`,
		`DELETE FROM turnout_positions WHERE turnout_id=?`,
		`DELETE FROM turnout_endpoints WHERE turnout_id=?`,
	} {
		if _, err := tx.ExecContext(ctx, query, turnout.ID); err != nil {
			return fmt.Errorf("replace turnout %q definition: %w", turnout.ID, err)
		}
	}
	for ordinal, endpoint := range turnout.Endpoints {
		if _, err := tx.ExecContext(ctx, `INSERT INTO turnout_endpoints(turnout_id,endpoint_id,linear_address,inverted,ordinal) VALUES(?,?,?,?,?)`, turnout.ID, endpoint.ID, endpoint.LinearAddress, boolInt(endpoint.Inverted), ordinal); err != nil {
			return fmt.Errorf("store turnout %q endpoint %q: %w", turnout.ID, endpoint.ID, err)
		}
	}
	for ordinal, position := range turnout.Positions {
		if _, err := tx.ExecContext(ctx, `INSERT INTO turnout_positions(turnout_id,position_id,label,ordinal) VALUES(?,?,?,?)`, turnout.ID, position.ID, position.Label, ordinal); err != nil {
			return fmt.Errorf("store turnout %q position %q: %w", turnout.ID, position.ID, err)
		}
		for endpointID, required := range position.Endpoints {
			if _, err := tx.ExecContext(ctx, `INSERT INTO turnout_position_endpoints(turnout_id,position_id,endpoint_id,required_position) VALUES(?,?,?,?)`, turnout.ID, position.ID, endpointID, required); err != nil {
				return fmt.Errorf("store turnout %q position %q endpoint %q: %w", turnout.ID, position.ID, endpointID, err)
			}
		}
	}
	data, err := json.Marshal(turnout.InitializationSequence)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO turnout_initialization(turnout_id,steps_json) VALUES(?,?) ON CONFLICT(turnout_id) DO UPDATE SET steps_json=excluded.steps_json`, turnout.ID, string(data)); err != nil {
		return err
	}

	return nil
}

func legacyState(position string) string {
	if position == "straight" || position == "diverging" {
		return position
	}
	return "unknown"
}
