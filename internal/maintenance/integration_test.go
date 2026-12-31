package maintenance_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/backup"
	"github.com/agm650/TrainPilot-server/internal/config"
	"github.com/agm650/TrainPilot-server/internal/maintenance"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/store"
)

func TestRetentionRealSQLiteCombinedDryRunBackupRestoreAndSafety(t *testing.T) {
	ctx := context.Background()
	cfg := config.Default()
	cfg.Database.Path = filepath.Join(t.TempDir(), "source.db")
	cfg.Maintenance.BackupDirectory = filepath.Join(t.TempDir(), "backups")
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
	old := now.Add(-20 * 24 * time.Hour)
	if err := db.CreateUser(ctx, model.User{ID: "operator", Username: "operator", Role: model.RoleAdministrator, Enabled: true, CreatedAt: old, UpdatedAt: old}, "kept-hash"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"released-session", "stopping-session"} {
		if err := db.CreateSession(ctx, model.Session{ID: id, UserID: "operator", ClientID: id, AccessHash: "a-" + id, RefreshHash: "r-" + id, AccessExpiry: old, RefreshExpiry: old, CreatedAt: old, LastSeenAt: old}); err != nil {
			t.Fatal(err)
		}
		if err := db.CreateLocomotive(ctx, model.Locomotive{ID: id, Name: id, DCCAddress: 3 + len(id), AddressKind: "short", SpeedSteps: 128}); err != nil {
			t.Fatal(err)
		}
	}
	for _, state := range []model.LeaseState{model.LeaseReleased, model.LeaseStopping} {
		id := string(state) + "-session"
		if err := db.CreateLease(ctx, model.ControlLease{ID: id, LocomotiveID: id, UserID: "operator", SessionID: id, State: state, AcquiredAt: old, RenewedAt: old, ExpiresAt: old}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.DB.ExecContext(ctx, `UPDATE control_leases SET released_at=? WHERE state='released'`, old.Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	if err := db.RequireFunctionOff(ctx, "stopping-session", 19, 2); err != nil {
		t.Fatal(err)
	}
	if err := db.AddAudit(ctx, store.AuditEvent{ID: "old-audit", OccurredAt: old, ActorType: "session", ActorID: "released-session", Action: "auth.logout"}); err != nil {
		t.Fatal(err)
	}
	manager := backup.NewManaged(cfg, "")
	report, _, _ := runRetentionFixture(t, &cfg, &db, now, maintenance.Request{Types: []string{"all"}})
	if !report.Complete || report.Results["audit"].Candidates != 1 || report.Results["leases"].Candidates != 1 || report.Results["sessions"].Candidates != 1 || report.Results["sessions"].Protected != 1 {
		t.Fatal(report)
	}
	if _, err := os.Stat(manager.Directory()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("dry run created backups", err)
	}
	if _, err := db.SessionByID(ctx, "released-session"); err != nil {
		t.Fatal("dry run deleted session", err)
	}
	report, deleted, backupName := runRetentionFixture(t, &cfg, &db, now, maintenance.Request{Types: []string{"all"}, Apply: true})
	if !report.Complete || backupName == "" || deleted["audit"] != 1 || deleted["leases"] != 1 || deleted["sessions"] != 1 {
		t.Fatal(report, err)
	}
	if _, err := db.SessionByID(ctx, "released-session"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("expired session retained", err)
	}
	if _, err := db.GetLease(ctx, "stopping-session"); err != nil {
		t.Fatal("safety state deleted", err)
	}
	offs, err := db.PendingFunctionOffs(ctx)
	if err != nil || len(offs) != 1 {
		t.Fatal(offs, err)
	}
	restored := filepath.Join(t.TempDir(), "restored")
	if err := backup.RestoreContext(ctx, filepath.Join(manager.Directory(), backupName), restored); err != nil {
		t.Fatal(err)
	}
	copy, err := store.Open(filepath.Join(restored, "database.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer copy.Close()
	if _, err := copy.GetLease(ctx, "released-session"); err != nil {
		t.Fatal("backup missing pre-purge history", err)
	}
	if _, err := copy.SessionByID(ctx, "released-session"); err != nil {
		t.Fatal("backup missing pre-purge session", err)
	}
	user, err := copy.GetUserByID(ctx, "operator")
	if err != nil || user.PasswordHash != "kept-hash" {
		t.Fatal("credentials changed", err)
	}
	if err := copy.CheckReady(ctx); err != nil {
		t.Fatal("restore not operational", err)
	}
	// A default rerun is idempotent and does not create an empty backup.
	again, _, _ := runRetentionFixture(t, &cfg, &db, now, maintenance.Request{Types: []string{"all"}, Apply: true})
	if !again.Complete || again.Backup != "" {
		t.Fatal(again, err)
	}
}
