package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/agm650/TrainPilot-server/internal/maintenance"
	"github.com/agm650/TrainPilot-server/internal/sqlite"
)

const oldSessionPredicate = `((revoked_at IS NOT NULL AND revoked_at COLLATE trainpilot_instant<=?) OR
 (revoked_at IS NULL AND access_expires_at COLLATE trainpilot_instant<=? AND refresh_expires_at COLLATE trainpilot_instant<=?))`
const sessionReferencesPredicate = `EXISTS(SELECT 1 FROM control_leases WHERE session_id=sessions.id)
 OR EXISTS(SELECT 1 FROM routes WHERE reserved_by_session=sessions.id)
 OR EXISTS(SELECT 1 FROM audit_events WHERE (actor_type='session' AND actor_id=sessions.id) OR (target_type='session' AND target_id=sessions.id))`

func (s *Store) PurgeSessionBatch(ctx context.Context, request maintenance.BatchRequest) (result maintenance.BatchResult, err error) {
	started := time.Now()
	defer func() { s.observe(ctx, "purge_sessions", started, err) }()
	if err = request.Validate(); err != nil {
		return
	}
	before := timeText(request.Before)
	references := sessionReferencesPredicate
	var referenceArgs []any
	if request.DryRun {
		leaseClause := `EXISTS(SELECT 1 FROM control_leases WHERE session_id=sessions.id`
		if request.ProjectLeaseBefore != nil {
			leaseClause += ` AND NOT(state='released' AND released_at IS NOT NULL AND released_at COLLATE trainpilot_instant<=? AND NOT EXISTS(SELECT 1 FROM lease_function_offs WHERE lease_id=control_leases.id))`
			referenceArgs = append(referenceArgs, timeText(*request.ProjectLeaseBefore))
		}
		auditClause := `EXISTS(SELECT 1 FROM audit_events WHERE ((actor_type='session' AND actor_id=sessions.id) OR (target_type='session' AND target_id=sessions.id))`
		if request.ProjectAuditBefore != nil {
			auditClause += ` AND NOT(occurred_at COLLATE trainpilot_instant<=?)`
			referenceArgs = append(referenceArgs, timeText(*request.ProjectAuditBefore))
		}
		references = leaseClause + `) OR EXISTS(SELECT 1 FROM routes WHERE reserved_by_session=sessions.id) OR ` + auditClause + `)`
	}
	protected := make(map[string]bool, len(request.ProtectedSessionIDs))
	for _, id := range request.ProtectedSessionIDs {
		protected[id] = true
	}
	err = s.DB.WithTransaction(ctx, func(tx *sqlite.Tx) error {
		args := append(referenceArgs, request.AfterID, before, before, before, request.Limit)
		rows, e := tx.QueryContext(ctx, `SELECT id,access_expires_at,refresh_expires_at,revoked_at,(`+references+`) FROM sessions
 WHERE id>? AND `+oldSessionPredicate+` ORDER BY id LIMIT ?`, args...)
		if e != nil {
			return e
		}
		var candidates []string
		for rows.Next() {
			var id, access, refresh string
			var revoked *string
			var referenced bool
			if e = rows.Scan(&id, &access, &refresh, &revoked, &referenced); e != nil {
				rows.Close()
				return e
			}
			// Invalid dates must never become eligible just because the instant
			// collation sorts malformed legacy values before valid timestamps.
			for _, v := range []string{access, refresh} {
				if _, e = parseTime(v); e != nil {
					rows.Close()
					return fmt.Errorf("invalid session retention date: %w", e)
				}
			}
			if revoked != nil {
				if _, e = parseTime(*revoked); e != nil {
					rows.Close()
					return fmt.Errorf("invalid revocation date: %w", e)
				}
			}
			result.Scanned++
			result.AfterID = id
			if referenced || protected[id] {
				result.Protected++
				continue
			}
			result.Candidates++
			candidates = append(candidates, id)
		}
		if e = rows.Err(); e != nil {
			rows.Close()
			return e
		}
		if e = rows.Close(); e != nil {
			return e
		}
		result.Done = result.Scanned < request.Limit
		if request.DryRun {
			return nil
		}
		for _, id := range candidates {
			res, e := tx.ExecContext(ctx, `DELETE FROM sessions WHERE id=? AND `+oldSessionPredicate+` AND NOT (`+sessionReferencesPredicate+`)`, id, before, before, before)
			if e != nil {
				return e
			}
			n, e := res.RowsAffected()
			if e != nil {
				return e
			}
			result.Deleted += int(n)
		}
		return nil
	})
	if err != nil {
		result.Deleted = 0
		result.Uncertain = errors.Is(err, sqlite.ErrRollbackFailed)
	}
	return
}
