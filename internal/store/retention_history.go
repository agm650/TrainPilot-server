package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/agm650/TrainPilot-server/internal/maintenance"
	"github.com/agm650/TrainPilot-server/internal/sqlite"
)

func (s *Store) PurgeAuditBatch(ctx context.Context, r maintenance.BatchRequest) (maintenance.BatchResult, error) {
	return s.purgeHistoryBatch(ctx, r, "audit_events", "occurred_at", false)
}
func (s *Store) PurgeLeaseBatch(ctx context.Context, r maintenance.BatchRequest) (maintenance.BatchResult, error) {
	return s.purgeHistoryBatch(ctx, r, "control_leases", "released_at", true)
}

// All SQL identifiers come from the two fixed entry points above.
func (s *Store) purgeHistoryBatch(ctx context.Context, r maintenance.BatchRequest, table, date string, leases bool) (result maintenance.BatchResult, err error) {
	started := time.Now()
	defer func() { s.observe(ctx, "purge_"+table, started, err) }()
	if err = r.Validate(); err != nil {
		return
	}
	predicate := date + " COLLATE trainpilot_instant<=?"
	protection := "0"
	if leases {
		predicate += " AND state='released' AND released_at IS NOT NULL"
		protection = "EXISTS(SELECT 1 FROM lease_function_offs WHERE lease_id=control_leases.id)"
	}
	err = s.DB.WithTransaction(ctx, func(tx *sqlite.Tx) error {
		rows, e := tx.QueryContext(ctx, "SELECT id,"+date+",("+protection+") FROM "+table+" WHERE id>? AND "+predicate+" ORDER BY id LIMIT ?", r.AfterID, timeText(r.Before), r.Limit)
		if e != nil {
			return e
		}
		var ids []string
		for rows.Next() {
			var id, at string
			var protected bool
			if e = rows.Scan(&id, &at, &protected); e != nil {
				rows.Close()
				return e
			}
			if _, e = parseTime(at); e != nil {
				rows.Close()
				return fmt.Errorf("invalid retention timestamp: %w", e)
			}
			result.Scanned++
			result.AfterID = id
			if protected {
				result.Protected++
			} else {
				result.Candidates++
				ids = append(ids, id)
			}
		}
		if e = rows.Err(); e != nil {
			rows.Close()
			return e
		}
		if e = rows.Close(); e != nil {
			return e
		}
		result.Done = result.Scanned < r.Limit
		if r.DryRun {
			return nil
		}
		for _, id := range ids {
			res, e := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE id=? AND "+predicate+" AND NOT ("+protection+")", id, timeText(r.Before))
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
