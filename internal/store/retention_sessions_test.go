package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/coordination"
	"github.com/agm650/TrainPilot-server/internal/maintenance"
	"github.com/agm650/TrainPilot-server/internal/model"
)

func retentionFixture(t *testing.T) (*Store, time.Time) {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "retention.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if err := db.CreateUser(context.Background(), model.User{ID: "user", Username: "retention-user", Role: model.RoleDriver, Enabled: true, CreatedAt: at, UpdatedAt: at}, "fixture-hash"); err != nil {
		t.Fatal(err)
	}
	return db, at
}
func retentionSession(t *testing.T, db *Store, at time.Time, id string) {
	t.Helper()
	err := db.CreateSession(context.Background(), model.Session{ID: id, UserID: "user", ClientID: id, AccessHash: "a-" + id, RefreshHash: "r-" + id, AccessExpiry: at, RefreshExpiry: at, CreatedAt: at.Add(-time.Hour), LastSeenAt: at.Add(-time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
}

func TestSessionPurgeRetentionReferencesDryRunAndIdempotence(t *testing.T) {
	db, cutoff := retentionFixture(t)
	ctx := context.Background()
	for _, id := range []string{"old", "boundary", "access-only", "revoked", "fresh-revocation", "route", "audit", "active", "stopping", "released", "in-flight"} {
		retentionSession(t, db, cutoff, id)
	}
	if _, err := db.DB.ExecContext(ctx, `UPDATE sessions SET refresh_expires_at=? WHERE id='access-only'`, timeText(cutoff.Add(time.Hour))); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id string
		at time.Time
	}{{"revoked", cutoff}, {"fresh-revocation", cutoff.Add(time.Nanosecond)}} {
		if err := db.RevokeSession(ctx, tc.id, tc.at); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB.ExecContext(ctx, `UPDATE sessions SET access_expires_at=?,refresh_expires_at=? WHERE id=?`, timeText(cutoff.Add(time.Hour)), timeText(cutoff.Add(time.Hour)), tc.id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.DB.ExecContext(ctx, `INSERT INTO routes(id,name,state,reserved_by_session) VALUES('route','Route','reserved','route')`); err != nil {
		t.Fatal(err)
	}
	if err := db.AddAudit(ctx, AuditEvent{ID: "audit", OccurredAt: cutoff, ActorType: "session", ActorID: "audit", Action: "auth.logout"}); err != nil {
		t.Fatal(err)
	}
	for i, state := range []model.LeaseState{model.LeaseActive, model.LeaseStopping, model.LeaseReleased} {
		id := string(state)
		if err := db.CreateLocomotive(ctx, model.Locomotive{ID: id, Name: id, DCCAddress: i + 1, AddressKind: "short", SpeedSteps: 128}); err != nil {
			t.Fatal(err)
		}
		if err := db.CreateLease(ctx, model.ControlLease{ID: id, LocomotiveID: id, UserID: "user", SessionID: id, State: state, AcquiredAt: cutoff, RenewedAt: cutoff, ExpiresAt: cutoff}); err != nil {
			t.Fatal(err)
		}
	}
	refs := coordination.NewSessionReferences()
	release := refs.Pin("in-flight")
	defer release()
	p := maintenance.NewSessionPurger(db, refs)
	r, err := p.Batch(ctx, maintenance.BatchRequest{Before: cutoff, Limit: 100, DryRun: true})
	if err != nil || r.Candidates != 3 || r.Deleted != 0 || r.Protected != 6 || r.Scanned != 9 {
		t.Fatal(r, err)
	}
	for _, id := range []string{"old", "boundary", "revoked"} {
		if _, err := db.SessionByID(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	r, err = p.Batch(ctx, maintenance.BatchRequest{Before: cutoff, Limit: 100})
	if err != nil || r.Deleted != 3 {
		t.Fatal(r, err)
	}
	r, err = p.Batch(ctx, maintenance.BatchRequest{Before: cutoff, Limit: 100})
	if err != nil || r.Deleted != 0 {
		t.Fatal(r, err)
	}
	for _, id := range []string{"old", "boundary", "revoked"} {
		if _, err := db.SessionByID(ctx, id); !errors.Is(err, ErrNotFound) {
			t.Fatal(id, err)
		}
	}
	release()
	r, err = p.Batch(ctx, maintenance.BatchRequest{Before: cutoff, Limit: 100})
	if err != nil || r.Deleted != 1 {
		t.Fatal(r, err)
	}
	rows, err := db.DB.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() {
		t.Fatal("foreign key violation")
	}
}

func TestSessionPurgePaginationMalformedDatesAndRollback(t *testing.T) {
	db, cutoff := retentionFixture(t)
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		retentionSession(t, db, cutoff, fmt.Sprint(i))
	}
	r, err := db.PurgeSessionBatch(ctx, maintenance.BatchRequest{Before: cutoff, Limit: 2})
	if err != nil || r.Deleted != 2 || r.Done {
		t.Fatal(r, err)
	}
	r, err = db.PurgeSessionBatch(ctx, maintenance.BatchRequest{Before: cutoff, AfterID: r.AfterID, Limit: 2})
	if err != nil || r.Deleted != 2 {
		t.Fatal(r, err)
	}
	if _, err := db.DB.ExecContext(ctx, `UPDATE sessions SET access_expires_at='broken' WHERE id='4'`); err != nil {
		t.Fatal(err)
	}
	r, err = db.PurgeSessionBatch(ctx, maintenance.BatchRequest{Before: cutoff, Limit: 2})
	if err == nil || r.Deleted != 0 {
		t.Fatal("malformed date deleted", r, err)
	}
	if _, err := db.SessionByID(ctx, "4"); err == nil {
		t.Fatal("expected malformed date scan error")
	}
	// A storage failure after selecting a candidate must roll back earlier deletes.
	if _, err := db.DB.ExecContext(ctx, `UPDATE sessions SET access_expires_at=? WHERE id='4'`, timeText(cutoff)); err != nil {
		t.Fatal(err)
	}
	retentionSession(t, db, cutoff, "5")
	if _, err := db.DB.ExecContext(ctx, `CREATE TRIGGER retention_failure BEFORE DELETE ON sessions WHEN old.id='5' BEGIN SELECT RAISE(ABORT,'injected purge failure'); END`); err != nil {
		t.Fatal(err)
	}
	r, err = db.PurgeSessionBatch(ctx, maintenance.BatchRequest{Before: cutoff, Limit: 100})
	if err == nil || r.Deleted != 0 {
		t.Fatal(r, err)
	}
	if _, err := db.SessionByID(ctx, "4"); err != nil {
		t.Fatal("partial delete committed", err)
	}
	if _, err := db.SessionByID(ctx, "5"); err != nil {
		t.Fatal(err)
	}
}
