package store_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/agm650/TrainPilot-server/internal/persistence/contracttest"
	"github.com/agm650/TrainPilot-server/internal/sqlite"
	"github.com/agm650/TrainPilot-server/internal/store"
)

func TestSQLiteBackendContract(t *testing.T) {
	contracttest.Run(t, func(t *testing.T) contracttest.Fixture {
		path := filepath.Join(t.TempDir(), "contract.db")
		open := func(t *testing.T) *store.Store {
			t.Helper()
			db, err := store.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			return db
		}
		primary := open(t)
		return contracttest.Fixture{
			Primary: primary, Independent: func(t *testing.T) contracttest.Repository { return open(t) }, ClosePrimary: primary.Close,
			UncertainCommit: func(ctx context.Context) error {
				return primary.DB.WithTransaction(ctx, func(tx *sqlite.Tx) error {
					if _, err := tx.ExecContext(ctx, `INSERT INTO audit_events(id,occurred_at,actor_type,actor_id,action,target_type,target_id,source,details_json) VALUES('uncertain','2026-01-01T00:00:00Z','system','','contract','test','','','{}')`); err != nil {
						return err
					}
					// Simulate lost transaction ownership after a committed effect.
					// The wrapper's COMMIT and ROLLBACK then fail on the real driver.
					_, err := tx.ExecContext(ctx, "COMMIT")
					return err
				})
			},
			CommittedEffect: func(ctx context.Context) (bool, error) {
				var count int
				err := primary.DB.QueryRowContext(ctx, `SELECT count(*) FROM audit_events WHERE id='uncertain'`).Scan(&count)
				return count == 1, err
			},
		}
	})
}
