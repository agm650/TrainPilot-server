package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/maintenance"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/sqlite"
)

func TestRetentionSchemaUpgradePreservesBaselineAndDatesReleaseConservatively(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v1.db")
	raw, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s := seedMigrationBaseline(t, raw)
	if _, err := raw.ExecContext(ctx, `UPDATE control_leases SET state='released' WHERE id='baseline-lease-0'; PRAGMA user_version=1`); err != nil {
		t.Fatal(err)
	}
	raw.Close()
	before := time.Now().UTC()
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var stamp string
	if err := s.DB.QueryRowContext(ctx, `SELECT released_at FROM control_leases WHERE id='baseline-lease-0'`).Scan(&stamp); err != nil {
		t.Fatal(err)
	}
	at, err := parseTime(stamp)
	if err != nil || at.Before(before) || at.After(time.Now().UTC()) {
		t.Fatal(stamp, err)
	}
	var untouched bool
	if err := s.DB.QueryRowContext(ctx, `SELECT released_at IS NULL FROM control_leases WHERE id='baseline-lease-1'`).Scan(&untouched); err != nil || !untouched {
		t.Fatal(untouched, err)
	}
	fingerprint, count, err := schemaFingerprint(ctx, s.DB)
	if err != nil || fingerprint != retentionSchemaFingerprint || count != 52 {
		t.Fatal(fingerprint, count, err)
	}
	if _, err := s.DB.ExecContext(ctx, "PRAGMA query_only=ON"); err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal("reopen changed schema", err)
	}
	if _, err := s.DB.ExecContext(ctx, "PRAGMA query_only=OFF"); err != nil {
		t.Fatal(err)
	}
	assertMigrationIntegrity(t, s)
}

func TestLeaseRetentionRequiresDefinitiveReleaseAndNoOffObligation(t *testing.T) {
	db, cutoff := retentionFixture(t)
	ctx := context.Background()
	retentionSession(t, db, cutoff, "session")
	for i, state := range []model.LeaseState{model.LeaseActive, model.LeaseStopping, model.LeaseReleased, model.LeaseReleased, model.LeaseReleased} {
		id := string(rune('a' + i))
		if err := db.CreateLocomotive(ctx, model.Locomotive{ID: id, Name: id, DCCAddress: i + 1, AddressKind: "short", SpeedSteps: 128}); err != nil {
			t.Fatal(err)
		}
		if err := db.CreateLease(ctx, model.ControlLease{ID: id, LocomotiveID: id, UserID: "user", SessionID: "session", State: state, AcquiredAt: cutoff, RenewedAt: cutoff, ExpiresAt: cutoff}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.DB.ExecContext(ctx, `UPDATE control_leases SET released_at=? WHERE id IN ('c','d')`, timeText(cutoff)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB.ExecContext(ctx, `UPDATE control_leases SET released_at=? WHERE id='e'`, timeText(cutoff.Add(time.Nanosecond))); err != nil {
		t.Fatal(err)
	}
	if err := db.RequireFunctionOff(ctx, "d", 4, 2); err != nil {
		t.Fatal(err)
	}
	r, err := db.PurgeLeaseBatch(ctx, maintenance.BatchRequest{Before: cutoff, Limit: 100, DryRun: true})
	if err != nil || r.Candidates != 1 || r.Protected != 1 || r.Deleted != 0 {
		t.Fatal(r, err)
	}
	r, err = db.PurgeLeaseBatch(ctx, maintenance.BatchRequest{Before: cutoff, Limit: 100})
	if err != nil || r.Deleted != 1 || r.Protected != 1 {
		t.Fatal(r, err)
	}
	for _, id := range []string{"a", "b", "d", "e"} {
		if _, err := db.GetLease(ctx, id); err != nil {
			t.Fatal(id, err)
		}
	}
	// The actual release timestamp is supplied by the control service's clock.
	if err := db.ReleaseLeaseAt(ctx, "a", "session", "test", cutoff.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := db.DB.QueryRowContext(ctx, `SELECT released_at FROM control_leases WHERE id='a'`).Scan(&got); err != nil || got != timeText(cutoff.Add(time.Hour)) {
		t.Fatal(got, err)
	}
}

func TestRetentionInventoryIncludesTableIndexAndDiskVolumes(t *testing.T) {
	db, at := retentionFixture(t)
	if err := db.AddAudit(context.Background(), AuditEvent{ID: "audit", OccurredAt: at, ActorType: "system", Action: "test"}); err != nil {
		t.Fatal(err)
	}
	inventory, err := db.RetentionInventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if inventory.Rows["audit_events"] != 1 || inventory.DatabaseBytes == 0 || inventory.AuditBytes == 0 || len(inventory.Volumes) < 37 {
		t.Fatal(inventory)
	}
	foundIndex := false
	for _, v := range inventory.Volumes {
		if v.Name == "idx_audit_retention" && v.Kind == "index" && v.Bytes > 0 {
			foundIndex = true
		}
	}
	if !foundIndex {
		t.Fatal("index volume absent")
	}
}

func TestRetentionSchemaCannotBeReadoptedAsUnversionedBaseline(t *testing.T) {
	db, _ := retentionFixture(t)
	ctx := context.Background()
	if _, err := db.DB.ExecContext(ctx, "PRAGMA user_version=0"); err != nil {
		t.Fatal(err)
	}
	before, _, err := schemaFingerprint(ctx, db.DB)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(ctx); !errors.Is(err, ErrUnsupportedSchema) {
		t.Fatal(err)
	}
	after, _, err := schemaFingerprint(ctx, db.DB)
	if err != nil || after != before {
		t.Fatal("unsupported schema changed", before, after, err)
	}
}
