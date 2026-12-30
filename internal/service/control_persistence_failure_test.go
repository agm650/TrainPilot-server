package service

import (
	"context"
	"strings"
	"testing"

	"github.com/agm650/TrainPilot-server/internal/observability"
	"github.com/agm650/TrainPilot-server/internal/station"
)

func TestPersistenceFailureBeforeDriveAndAfterTransmittedStop(t *testing.T) {
	ctx := context.Background()
	c, db, sim, clk, user, sess := newControlFixture(t)
	metrics := observability.New(":memory:")
	c.SetMetrics(metrics)
	if err := c.SetTrackPower(ctx, user, true); err != nil {
		t.Fatal(err)
	}
	lease, err := c.Acquire(ctx, user, sess, "loco-bb26001")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Throttle(ctx, user, sess, lease.LocomotiveID, lease.ID, 40, station.Forward); err != nil {
		t.Fatal(err)
	}
	before, err := db.GetLease(ctx, lease.ID)
	if err != nil {
		t.Fatal(err)
	}
	// A real SQLite write failure, scoped to this disposable lease table.
	if _, err := db.DB.ExecContext(ctx, `CREATE TRIGGER reject_lease_update BEFORE UPDATE ON control_leases BEGIN SELECT RAISE(FAIL, 'fixture write failure'); END`); err != nil {
		t.Fatal(err)
	}
	changes, _, unsubscribe := c.events.SubscribeTypesWithOverflow(8, "locomotive.speed.changed")
	defer unsubscribe()
	if err := c.Throttle(ctx, user, sess, lease.LocomotiveID, lease.ID, 60, station.Forward); err == nil {
		t.Fatal("drive admitted after failed renewal")
	}
	if sim.Loco(2601).Speed != 0.4 {
		t.Fatal("failed renewal sent movement")
	}
	select {
	case e := <-changes:
		t.Fatalf("false drive success: %+v", e)
	default:
	}
	if err := c.Throttle(ctx, user, sess, lease.LocomotiveID, lease.ID, 0, station.Forward); err != nil {
		t.Fatalf("transmitted STOP: %v", err)
	}
	if sim.Loco(2601).Speed != 0 {
		t.Fatal("STOP not transmitted")
	}
	select {
	case <-changes:
	default:
		t.Fatal("transmitted STOP event missing")
	}
	after, err := db.GetLease(ctx, lease.ID)
	if err != nil || !after.ExpiresAt.Equal(before.ExpiresAt) || after.State != before.State {
		t.Fatalf("lease changed after failed write: %+v err=%v", after, err)
	}
	if !strings.Contains(scrapeServiceMetrics(t, metrics), `trainpilot_control_lease_operations_total{operation="heartbeat",result="error"}`) {
		t.Fatal("failed STOP renewal metric missing")
	}
	if _, err := db.DB.ExecContext(ctx, "DROP TRIGGER reject_lease_update"); err != nil {
		t.Fatal(err)
	}
	clk.Set(before.ExpiresAt)
	if err := c.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	clk.Advance(c.stopGrace)
	if err := c.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Acquire(ctx, user, sess, lease.LocomotiveID); err != nil {
		t.Fatalf("reconciliation: %v", err)
	}
}
