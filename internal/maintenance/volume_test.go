package maintenance_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/backup"
	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/config"
	"github.com/agm650/TrainPilot-server/internal/coordination"
	"github.com/agm650/TrainPilot-server/internal/maintenance"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/sqlite"
	"github.com/agm650/TrainPilot-server/internal/store"
)

func TestRetentionRepresentativeVolumeAndBatches(t *testing.T) {
	ctx := context.Background()
	cfg := config.Default()
	cfg.Database.Path = filepath.Join(t.TempDir(), "volume.db")
	cfg.Maintenance.BackupDirectory = filepath.Join(t.TempDir(), "backups")
	cfg.Maintenance.BatchSize = 20
	db, err := store.Open(cfg.Database.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if db != nil {
			_ = db.Close()
		}
	}()
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	old := now.Add(-30 * 24 * time.Hour)
	stamp := old.Format(time.RFC3339Nano)
	if err := db.CreateUser(ctx, model.User{ID: "operator", Username: "operator", Role: model.RoleAdministrator, Enabled: true, CreatedAt: now, UpdatedAt: now}, "fixture-hash"); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateLocomotive(ctx, model.Locomotive{ID: "loco", Name: "Fixture", DCCAddress: 3, AddressKind: "short", SpeedSteps: 128}); err != nil {
		t.Fatal(err)
	}
	initial, err := db.RetentionInventory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	err = db.DB.WithTransaction(ctx, func(tx *sqlite.Tx) error {
		for i := 0; i < 1000; i++ {
			id := fmt.Sprintf("record-%04d", i)
			if _, err := tx.ExecContext(ctx, `INSERT INTO sessions(id,user_id,client_id,access_token_hash,refresh_token_hash,access_expires_at,refresh_expires_at,created_at,last_seen_at) VALUES(?,'operator','fixture',?,?,?,?,?,?)`, id, "a-"+id, "r-"+id, stamp, stamp, stamp, stamp); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO control_leases(id,locomotive_id,user_id,session_id,state,acquired_at,renewed_at,expires_at,released_at) VALUES(?,'loco','operator',?,'released',?,?,?,?)`, id, id, stamp, stamp, stamp, stamp); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO audit_events(id,occurred_at,actor_type,actor_id,action,target_type,target_id,details_json) VALUES(?,?,'session',?,'auth.logout','session',?,'{"phase":"result","result":"success","operation_id":"bounded-fixture-operation"}')`, id, stamp, id, id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	grown, err := db.RetentionInventory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"sessions", "control_leases", "audit_events"} {
		if grown.Rows[table] != 1000 {
			t.Fatal(table, grown.Rows)
		}
	}
	total := func(i maintenance.Inventory) int64 {
		var n int64
		for _, v := range i.Volumes {
			n += v.Bytes
		}
		return n
	}
	if total(grown) <= total(initial) {
		t.Fatal("volume did not grow", initial, grown)
	}
	started := time.Now()
	remaining := map[string]int{"sessions": 1000, "leases": 1000, "audit": 1000}
	var completed bool
	var recoveries int
	for invocation := 0; invocation < 6; invocation++ {
		svc, err := maintenance.New(cfg.Maintenance, db, coordination.NewSessionReferences(), backup.NewManaged(cfg, ""), clock.NewFake(now), time.UTC, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		report, runErr := svc.Run(ctx, maintenance.Request{Types: []string{"all"}, Apply: true})
		if runErr != nil && !errors.Is(runErr, context.DeadlineExceeded) {
			t.Fatal(report, runErr)
		}
		if runErr != nil && report.Complete {
			t.Fatal("failed maintenance claimed completion", report)
		}
		for kind, query := range map[string]string{
			"sessions": "SELECT count(*) FROM sessions",
			"leases":   "SELECT count(*) FROM control_leases",
			"audit":    "SELECT count(*) FROM audit_events WHERE occurred_at COLLATE trainpilot_instant<=?",
		} {
			var left int
			var args []any
			if kind == "audit" {
				args = []any{stamp}
			}
			if err := db.DB.QueryRowContext(ctx, query, args...).Scan(&left); err != nil {
				t.Fatal(err)
			}
			deleted := remaining[kind] - left
			result := report.Results[kind]
			if deleted < result.Deleted || (!result.Uncertain && deleted != result.Deleted) {
				t.Fatalf("%s: observed deletion=%d, reported=%+v", kind, deleted, result)
			}
			remaining[kind] = left
		}
		if runErr == nil {
			if !report.Complete {
				t.Fatal("successful run incomplete", report)
			}
			for kind, left := range remaining {
				if left != 0 {
					t.Fatal(kind, "eligible rows remain", left)
				}
			}
			completed = true
			break
		}
		// Race instrumentation can exhaust a production batch deadline. Never
		// replay an uncertain batch: inspect the committed state, verify integrity,
		// reopen a new store and explicitly start another operator invocation.
		var integrity string
		if err := db.DB.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
			t.Fatal(integrity, err)
		}
		rows, err := db.DB.QueryContext(ctx, "PRAGMA foreign_key_check")
		if err != nil {
			t.Fatal(err)
		}
		violation := rows.Next()
		rowsErr := rows.Err()
		closeErr := rows.Close()
		if violation || rowsErr != nil || closeErr != nil {
			t.Fatal("foreign key violation", violation, rowsErr, closeErr)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		db, err = store.Open(cfg.Database.Path)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.CheckReady(ctx); err != nil {
			t.Fatal(err)
		}
		cfg.Maintenance.BatchSize = max(1, cfg.Maintenance.BatchSize/2)
		recoveries++
		t.Logf("validated explicit recovery %d after %v; remaining=%v, next batch=%d", recoveries, runErr, remaining, cfg.Maintenance.BatchSize)
	}
	elapsed := time.Since(started)
	if !completed {
		t.Fatal("bounded recovery did not complete", remaining)
	}
	after, err := db.RetentionInventory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if after.Rows["sessions"] != 0 || after.Rows["control_leases"] != 0 {
		t.Fatal(after.Rows)
	}
	t.Logf("1000 rows/type: initial allocated=%d B, grown allocated=%d B, audit table=%d B, DB=%d B, WAL=%d B; purge+verified backup=%s; explicit recoveries=%d; after allocated=%d B, DB=%d B", total(initial), total(grown), grown.AuditBytes, grown.DatabaseBytes, grown.WALBytes, elapsed, recoveries, total(after), after.DatabaseBytes)
}
