package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/sqlite"
)

func scanLease(scanner interface{ Scan(...any) error }) (model.ControlLease, error) {
	var l model.ControlLease
	var acquired, renewed, expires string
	var release sql.NullString
	err := scanner.Scan(&l.ID, &l.LocomotiveID, &l.UserID, &l.SessionID, &l.State, &acquired, &renewed, &expires, &release, &l.ReleaseReason)
	if err != nil {
		return l, err
	}
	if l.AcquiredAt, err = parseTime(acquired); err != nil {
		return l, err
	}
	if l.RenewedAt, err = parseTime(renewed); err != nil {
		return l, err
	}
	if l.ExpiresAt, err = parseTime(expires); err != nil {
		return l, err
	}
	l.ReleaseAfter, err = nullableTime(release)
	return l, err
}
func (s *Store) CreateLease(ctx context.Context, l model.ControlLease) (err error) {
	started := time.Now()
	defer func() { s.observe(ctx, "create_lease", started, err) }()
	_, err = s.DB.ExecContext(ctx, `INSERT INTO control_leases(id,locomotive_id,user_id,session_id,state,acquired_at,renewed_at,expires_at,release_after,release_reason) VALUES(?,?,?,?,?,?,?,?,?,?)`, l.ID, l.LocomotiveID, l.UserID, l.SessionID, l.State, timeText(l.AcquiredAt), timeText(l.RenewedAt), timeText(l.ExpiresAt), nil, l.ReleaseReason)
	if isUnique(err) {
		err = ErrConflict
	}
	return err
}
func (s *Store) GetLease(ctx context.Context, id string) (lease model.ControlLease, err error) {
	started := time.Now()
	defer func() { s.observe(ctx, "get_lease", started, err) }()
	row := s.DB.QueryRowContext(ctx, `SELECT id,locomotive_id,user_id,session_id,state,acquired_at,renewed_at,expires_at,release_after,release_reason FROM control_leases WHERE id=?`, id)
	lease, err = scanLease(row)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return lease, err
}
func (s *Store) LiveLeaseForLoco(ctx context.Context, locoID string) (model.ControlLease, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT id,locomotive_id,user_id,session_id,state,acquired_at,renewed_at,expires_at,release_after,release_reason FROM control_leases WHERE locomotive_id=? AND state IN ('active','stopping')`, locoID)
	l, err := scanLease(row)
	if errors.Is(err, sql.ErrNoRows) {
		return l, ErrNotFound
	}
	return l, err
}

// LiveLeases returns every lease which still participates in locomotive
// exclusivity. Expiry timestamps are deliberately not filtered here: until
// Sweep transitions an expired active lease, acquisition still considers the
// locomotive occupied through the live-lease unique index.
func (s *Store) LiveLeases(ctx context.Context, _ time.Time) (leases []model.ControlLease, err error) {
	started := time.Now()
	defer func() { s.observe(ctx, "list_live_leases", started, err) }()
	rows, err := s.DB.QueryContext(ctx, `SELECT id,locomotive_id,user_id,session_id,state,acquired_at,renewed_at,expires_at,release_after,release_reason FROM control_leases WHERE state IN ('active','stopping') ORDER BY acquired_at COLLATE trainpilot_instant,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	leases = make([]model.ControlLease, 0)
	for rows.Next() {
		lease, err := scanLease(rows)
		if err != nil {
			return nil, err
		}
		leases = append(leases, lease)
	}
	err = rows.Err()
	return leases, err
}

func (s *Store) LiveLeasesForSession(ctx context.Context, sessionID string) ([]model.ControlLease, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,locomotive_id,user_id,session_id,state,acquired_at,renewed_at,expires_at,release_after,release_reason FROM control_leases WHERE session_id=? AND state IN ('active','stopping') ORDER BY acquired_at COLLATE trainpilot_instant`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	leases := make([]model.ControlLease, 0)
	for rows.Next() {
		lease, err := scanLease(rows)
		if err != nil {
			return nil, err
		}
		leases = append(leases, lease)
	}
	return leases, rows.Err()
}
func (s *Store) HeartbeatLease(ctx context.Context, id, sessionID string, renewed, expires time.Time) (err error) {
	started := time.Now()
	defer func() { s.observe(ctx, "heartbeat_lease", started, err) }()
	res, err := s.DB.ExecContext(ctx, `UPDATE control_leases SET renewed_at=?,expires_at=? WHERE id=? AND session_id=? AND state='active' AND expires_at COLLATE trainpilot_instant>?`, timeText(renewed), timeText(expires), id, sessionID, timeText(renewed))
	if err != nil {
		return err
	}
	err = requireAffected(res)
	return err
}

func (s *Store) TransferActiveLease(ctx context.Context, leaseID, userID, fromSessionID, toSessionID string, renewedAt, expiresAt time.Time) (model.ControlLease, error) {
	row := s.DB.QueryRowContext(ctx, `UPDATE control_leases
		SET session_id=?,renewed_at=?,expires_at=?
		WHERE id=? AND user_id=? AND session_id=? AND state='active' AND expires_at COLLATE trainpilot_instant>?
		RETURNING id,locomotive_id,user_id,session_id,state,acquired_at,renewed_at,expires_at,release_after,release_reason`,
		toSessionID, timeText(renewedAt), timeText(expiresAt), leaseID, userID, fromSessionID, timeText(renewedAt))
	lease, err := scanLease(row)
	if errors.Is(err, sql.ErrNoRows) {
		return model.ControlLease{}, ErrNotFound
	}
	return lease, err
}

// RenewActiveLeaseForCommand validates ownership and extends an unexpired lease
// in one statement. This prevents a command from reviving a lease which has
// already reached its inactivity deadline but has not yet been swept.
func (s *Store) RenewActiveLeaseForCommand(ctx context.Context, id, locomotiveID, sessionID string, now, expires time.Time) (err error) {
	started := time.Now()
	defer func() { s.observe(ctx, "renew_lease", started, err) }()
	res, err := s.DB.ExecContext(ctx, `UPDATE control_leases SET renewed_at=?,expires_at=? WHERE id=? AND locomotive_id=? AND session_id=? AND state='active' AND expires_at COLLATE trainpilot_instant>?`,
		timeText(now), timeText(expires), id, locomotiveID, sessionID, timeText(now))
	if err != nil {
		return err
	}
	err = requireAffected(res)
	return err
}
func (s *Store) ExpiredActiveLeases(ctx context.Context, now time.Time) ([]model.ControlLease, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,locomotive_id,user_id,session_id,state,acquired_at,renewed_at,expires_at,release_after,release_reason FROM control_leases WHERE state='active' AND expires_at COLLATE trainpilot_instant<=?`, timeText(now))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.ControlLease
	for rows.Next() {
		l, err := scanLease(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}
func (s *Store) MarkLeaseStopping(ctx context.Context, id, reason string, releaseAfter time.Time) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE control_leases SET state='stopping',release_reason=?,release_after=? WHERE id=? AND state='active'`, reason, timeText(releaseAfter), id)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

func (s *Store) MarkLeaseStoppingForSession(ctx context.Context, id, sessionID, reason string, releaseAfter time.Time) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE control_leases SET state='stopping',release_reason=?,release_after=? WHERE id=? AND session_id=? AND state='active'`, reason, timeText(releaseAfter), id, sessionID)
	if err != nil {
		return err
	}
	return requireAffected(res)
}
func (s *Store) StoppingLeasesReady(ctx context.Context, now time.Time) ([]model.ControlLease, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,locomotive_id,user_id,session_id,state,acquired_at,renewed_at,expires_at,release_after,release_reason FROM control_leases WHERE state='stopping' AND release_after COLLATE trainpilot_instant<=?`, timeText(now))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.ControlLease
	for rows.Next() {
		l, err := scanLease(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}
func (s *Store) ReleaseLease(ctx context.Context, id, sessionID, reason string) (err error) {
	started := time.Now()
	defer func() { s.observe(ctx, "release_lease", started, err) }()
	q := `UPDATE control_leases SET state='released',release_reason=?,release_after=NULL WHERE id=? AND (state='active' OR (state='stopping' AND release_after IS NOT NULL)) AND NOT EXISTS(SELECT 1 FROM lease_function_offs WHERE lease_id=control_leases.id)`
	args := []any{reason, id}
	if sessionID != "" {
		q += ` AND session_id=?`
		args = append(args, sessionID)
	}
	res, err := s.DB.ExecContext(ctx, q, args...)
	if err != nil {
		return err
	}
	err = requireAffected(res)
	return err
}

// Older stopping leases carried a grace deadline even when STOP failed.
// Invalidate those deadlines exactly once and conservatively recover any
// configured momentary function on a pre-upgrade live lease.
func (s *Store) migrateLeaseStops(ctx context.Context) error {
	return s.DB.WithTransaction(ctx, func(tx *sqlite.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT 1 FROM sqlite_master WHERE type='table' AND name='lease_function_offs'")
		if err != nil {
			return err
		}
		exists := rows.Next()
		if err := rows.Close(); err != nil {
			return err
		}
		if err := rows.Err(); err != nil || exists {
			return err
		}
		if _, err := tx.ExecContext(ctx, `CREATE TABLE lease_function_offs (
            lease_id TEXT NOT NULL REFERENCES control_leases(id) ON DELETE CASCADE,
            address INTEGER NOT NULL, number INTEGER NOT NULL,
            PRIMARY KEY(lease_id,number))`); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE control_leases SET release_after=NULL WHERE state='stopping'`); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO lease_function_offs SELECT l.id,c.dcc_address,json_extract(f.value,'$.number')
            FROM control_leases l JOIN locomotives c ON c.id=l.locomotive_id,json_each(c.functions_json) f
            WHERE l.state IN ('active','stopping') AND json_extract(f.value,'$.momentary')=1`)
		return err
	})
}

func (s *Store) BeginLeaseStop(ctx context.Context, l model.ControlLease, reason string) (err error) {
	started := time.Now()
	defer func() { s.observe(ctx, "begin_lease_stop", started, err) }()
	query := `UPDATE control_leases SET state='stopping',release_reason=?,release_after=NULL WHERE id=? AND session_id=? AND state='active'`
	args := []any{reason, l.ID, l.SessionID}
	if reason == "heartbeat_timeout" {
		query += " AND expires_at COLLATE trainpilot_instant=?"
		args = append(args, timeText(l.ExpiresAt))
	}
	res, err := s.DB.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

func (s *Store) RecordLeaseStop(ctx context.Context, id string, after time.Time) (err error) {
	started := time.Now()
	defer func() { s.observe(ctx, "record_lease_stop", started, err) }()
	res, err := s.DB.ExecContext(ctx, `UPDATE control_leases SET release_after=? WHERE id=? AND state='stopping' AND release_after IS NULL`, timeText(after), id)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

type FunctionOff struct {
	LeaseID, SessionID, LocomotiveID string
	Address, Number                  int
}

func (s *Store) PendingFunctionOffs(ctx context.Context) ([]FunctionOff, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT l.id,l.session_id,l.locomotive_id,f.address,f.number FROM lease_function_offs f JOIN control_leases l ON l.id=f.lease_id ORDER BY l.id,f.number`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []FunctionOff
	for rows.Next() {
		var f FunctionOff
		if err := rows.Scan(&f.LeaseID, &f.SessionID, &f.LocomotiveID, &f.Address, &f.Number); err != nil {
			return nil, err
		}
		result = append(result, f)
	}
	return result, rows.Err()
}
func (s *Store) RequireFunctionOff(ctx context.Context, leaseID string, address, number int) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO lease_function_offs(lease_id,address,number) VALUES(?,?,?) ON CONFLICT(lease_id,number) DO NOTHING`, leaseID, address, number)
	return err
}
func (s *Store) CompleteFunctionOff(ctx context.Context, leaseID string, number int) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM lease_function_offs WHERE lease_id=? AND number=?`, leaseID, number)
	return err
}
