package maintenance_test

import (
	"context"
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
	defer db.Close()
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
	svc, err := maintenance.New(cfg.Maintenance, db, coordination.NewSessionReferences(), backup.NewManaged(cfg, ""), clock.NewFake(now), time.UTC, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	report, err := svc.Run(ctx, maintenance.Request{Types: []string{"all"}, Apply: true})
	elapsed := time.Since(started)
	if err != nil || !report.Complete {
		t.Fatal(report, err)
	}
	for _, kind := range []string{"sessions", "leases", "audit"} {
		if report.Results[kind].Deleted != 1000 {
			t.Fatal(kind, report.Results)
		}
	}
	after, err := db.RetentionInventory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if after.Rows["sessions"] != 0 || after.Rows["control_leases"] != 0 {
		t.Fatal(after.Rows)
	}
	t.Logf("1000 rows/type: initial allocated=%d B, grown allocated=%d B, audit table=%d B, DB=%d B, WAL=%d B; purge+verified backup=%s; after allocated=%d B, DB=%d B", total(initial), total(grown), grown.AuditBytes, grown.DatabaseBytes, grown.WALBytes, elapsed, total(after), after.DatabaseBytes)
}
