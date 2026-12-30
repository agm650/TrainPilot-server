package store

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/sqlite"
)

const dccexBindingColumns = `station_identity,turnout_id,endpoint_id,object_id,linear_address,revision,created_address,active`

func validateDCCEXIdentity(identity string) error {
	if identity == "" || identity != strings.TrimSpace(identity) || len(identity) > 128 || strings.ContainsAny(identity, "\r\n\x00") {
		return fmt.Errorf("%w: invalid DCC-EX installation identity", ErrConflict)
	}
	return nil
}

// TurnoutCommandDefinitionEqual excludes runtime observations and targets.
func TurnoutCommandDefinitionEqual(a, b model.Turnout) bool {
	return a.ID == b.ID && a.Kind == b.Kind && reflect.DeepEqual(a.Endpoints, b.Endpoints) && reflect.DeepEqual(a.Positions, b.Positions) && reflect.DeepEqual(a.InitializationSequence, b.InitializationSequence)
}

// PrepareDCCEXTurnoutCommand closes the get-definition/import race before a
// declared command becomes pending. Subsequent imports cannot remap a pending
// turnout. The routing lock is acquired once, without a recursive store call.
func (s *Store) PrepareDCCEXTurnoutCommand(ctx context.Context, expected model.Turnout, position string) (err error) {
	started := time.Now()
	defer func() { s.observe(ctx, "prepare_turnout", started, err) }()
	unlock := s.lockSignalRoutingMutation()
	defer unlock()
	return s.DB.WithTransaction(ctx, func(tx *sqlite.Tx) error {
		current, err := readCommandTurnout(ctx, tx, expected.ID)
		if err != nil {
			return err
		}
		if !TurnoutCommandDefinitionEqual(current, expected) {
			return fmt.Errorf("%w: turnout definition changed before command preparation", ErrConflict)
		}
		if _, ok := current.Position(position); !ok {
			return fmt.Errorf("%w: turnout position is no longer declared", ErrConflict)
		}
		legacy := position
		if legacy != "straight" && legacy != "diverging" {
			legacy = "unknown"
		}
		result, err := tx.ExecContext(ctx, `UPDATE turnouts SET desired_position=?,pending=1,command_status='pending',desired_state=? WHERE id=?`, position, legacy, expected.ID)
		if err != nil {
			return err
		}
		return requireAffected(result)
	})
}

// SyncDCCEXTurnoutBindings reserves stable IDs from one atomic layout snapshot.
// occupiedIDs is a central inventory, not proof of ownership. This method does
// no hardware I/O and never changes observations or confirms an initial state.
// Retired records are retained, preventing ID reuse and lost provenance.
func (s *Store) SyncDCCEXTurnoutBindings(ctx context.Context, identity string, occupiedIDs []int) ([]model.DCCEXTurnoutBinding, error) {
	if err := validateDCCEXIdentity(identity); err != nil {
		return nil, err
	}
	used := map[int]bool{}
	for _, id := range occupiedIDs {
		if id < 0 || id > model.MaxDCCEXTurnoutObjectID {
			return nil, fmt.Errorf("%w: invalid central turnout ID %d", ErrConflict, id)
		}
		used[id] = true
	}
	out := []model.DCCEXTurnoutBinding{}
	err := s.DB.WithTransaction(ctx, func(tx *sqlite.Tx) error {
		type key struct{ turnout, endpoint string }
		previous := map[key]model.DCCEXTurnoutBinding{}
		rows, err := tx.QueryContext(ctx, `SELECT `+dccexBindingColumns+` FROM dccex_turnout_bindings WHERE station_identity=?`, identity)
		if err != nil {
			return err
		}
		for rows.Next() {
			var b model.DCCEXTurnoutBinding
			if err := rows.Scan(&b.StationIdentity, &b.TurnoutID, &b.EndpointID, &b.ObjectID, &b.LinearAddress, &b.Revision, &b.CreatedAddress, &b.Active); err != nil {
				rows.Close()
				return err
			}
			previous[key{b.TurnoutID, b.EndpointID}] = b
			used[b.ObjectID] = true
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		rows, err = tx.QueryContext(ctx, `SELECT turnout_id,endpoint_id,linear_address FROM turnout_endpoints ORDER BY turnout_id,endpoint_id`)
		if err != nil {
			return err
		}
		for rows.Next() {
			b := model.DCCEXTurnoutBinding{StationIdentity: identity, Active: true, Revision: 1}
			if err := rows.Scan(&b.TurnoutID, &b.EndpointID, &b.LinearAddress); err != nil {
				rows.Close()
				return err
			}
			if old, ok := previous[key{b.TurnoutID, b.EndpointID}]; ok {
				b.ObjectID, b.CreatedAddress, b.Revision = old.ObjectID, old.CreatedAddress, old.Revision
				if old.LinearAddress != b.LinearAddress || !old.Active {
					b.Revision++
				}
			} else {
				for id := 1; id <= model.MaxDCCEXTurnoutObjectID; id++ {
					if !used[id] {
						b.ObjectID, used[id] = id, true
						break
					}
				}
				if b.ObjectID == 0 {
					rows.Close()
					return fmt.Errorf("%w: DCC-EX turnout IDs exhausted", ErrConflict)
				}
			}
			out = append(out, b)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		// Deactivate first so address swaps never violate the active-address index.
		if _, err := tx.ExecContext(ctx, `UPDATE dccex_turnout_bindings SET active=0,revision=revision+CASE WHEN active=1 THEN 1 ELSE 0 END WHERE station_identity=?`, identity); err != nil {
			return err
		}
		for _, b := range out {
			_, err := tx.ExecContext(ctx, `INSERT INTO dccex_turnout_bindings (`+dccexBindingColumns+`) VALUES(?,?,?,?,?,?,?,1)
				ON CONFLICT(station_identity,turnout_id,endpoint_id) DO UPDATE SET linear_address=excluded.linear_address,revision=excluded.revision,active=1`,
				b.StationIdentity, b.TurnoutID, b.EndpointID, b.ObjectID, b.LinearAddress, b.Revision, b.CreatedAddress)
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ListDCCEXTurnoutBindings includes retired records for diagnostics/cleanup.
func (s *Store) ListDCCEXTurnoutBindings(ctx context.Context, identity string) ([]model.DCCEXTurnoutBinding, error) {
	if err := validateDCCEXIdentity(identity); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+dccexBindingColumns+` FROM dccex_turnout_bindings WHERE station_identity=? ORDER BY object_id`, identity)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.DCCEXTurnoutBinding{}
	for rows.Next() {
		var b model.DCCEXTurnoutBinding
		if err := rows.Scan(&b.StationIdentity, &b.TurnoutID, &b.EndpointID, &b.ObjectID, &b.LinearAddress, &b.Revision, &b.CreatedAddress, &b.Active); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// ConfirmDCCEXTurnoutDeclaration records only locally established provenance.
// Call after creation/owned correction and read-only definition verification,
// never for a matching foreign object. A stale binding cannot acquire ownership.
func (s *Store) ConfirmDCCEXTurnoutDeclaration(ctx context.Context, b model.DCCEXTurnoutBinding) error {
	if err := validateDCCEXIdentity(b.StationIdentity); err != nil {
		return err
	}
	result, err := s.DB.ExecContext(ctx, `UPDATE dccex_turnout_bindings SET created_address=linear_address WHERE station_identity=? AND turnout_id=? AND endpoint_id=? AND object_id=? AND revision=? AND linear_address=? AND active=1 AND EXISTS(SELECT 1 FROM turnout_endpoints e WHERE e.turnout_id=dccex_turnout_bindings.turnout_id AND e.endpoint_id=dccex_turnout_bindings.endpoint_id AND e.linear_address=dccex_turnout_bindings.linear_address)`,
		b.StationIdentity, b.TurnoutID, b.EndpointID, b.ObjectID, b.Revision, b.LinearAddress)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count == 0 {
		return fmt.Errorf("%w: obsolete DCC-EX turnout binding", ErrConflict)
	}
	return err
}

// WithCurrentDCCEXTurnoutBinding holds a preemptible configuration read lease.
// Import/remapping cancels native I/O before its mutation commits. No SQLite
// transaction is held while use performs transport operations.
func (s *Store) WithCurrentDCCEXTurnoutBinding(ctx context.Context, b model.DCCEXTurnoutBinding, use func(context.Context) error) error {
	return s.WithTurnoutConfiguration(ctx, func(lease context.Context) error {
		var count int
		err := s.DB.QueryRowContext(lease, `SELECT COUNT(*) FROM dccex_turnout_bindings b JOIN turnout_endpoints e ON e.turnout_id=b.turnout_id AND e.endpoint_id=b.endpoint_id WHERE b.station_identity=? AND b.turnout_id=? AND b.endpoint_id=? AND b.object_id=? AND b.linear_address=? AND b.revision=? AND b.active=1 AND e.linear_address=b.linear_address`, b.StationIdentity, b.TurnoutID, b.EndpointID, b.ObjectID, b.LinearAddress, b.Revision).Scan(&count)
		if err != nil {
			return err
		}
		if count != 1 {
			return fmt.Errorf("%w: obsolete DCC-EX turnout binding", ErrConflict)
		}
		return use(lease)
	})
}
