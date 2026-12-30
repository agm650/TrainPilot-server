package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/observability"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/station/simulator"
)

func TestSafetyInventoryAndAuthDiagnostics(t *testing.T) {
	ctx := context.Background()
	driver := &rejectZeroSpeed{Simulator: simulator.New(), fail: true}
	if err := driver.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	control, db, clk, user, session := newControlFixtureWithStation(t, driver)
	metrics := observability.New(":memory:")
	db.SetMetrics(metrics)
	control.SetMetrics(metrics)
	if err := control.SetTrackPower(ctx, user, true); err != nil {
		t.Fatal(err)
	}
	lease, err := control.Acquire(ctx, user, session, "loco-bb26001")
	if err != nil {
		t.Fatal(err)
	}
	if err := control.Throttle(ctx, user, session, lease.LocomotiveID, lease.ID, 40, station.Forward); err != nil {
		t.Fatal(err)
	}
	if err := control.Release(ctx, lease.ID, session); err == nil {
		t.Fatal("STOP failure not reported")
	}
	if err := control.Sweep(ctx); err == nil {
		t.Fatal("STOP retry failure not reported")
	}
	body := scrapeServiceMetrics(t, metrics)
	for _, sample := range []string{
		`trainpilot_control_inventory_available 1`,
		`trainpilot_control_stop_obligations{stage="pending"} 1`,
		`trainpilot_safety_operations_total{operation="lease_stop",result="error"} 2`,
	} {
		if !strings.Contains(body, sample) {
			t.Fatalf("missing sample %s", sample)
		}
	}
	// The driver recovers, but grace and OFF obligations remain visible.
	driver.fail = false
	if err := control.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if err := control.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	body = scrapeServiceMetrics(t, metrics)
	if !strings.Contains(body, `trainpilot_control_stop_obligations{stage="grace_or_off"} 1`) {
		t.Fatal("grace obligation missing")
	}
	clk.Advance(control.stopGrace)
	if err := control.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if err := control.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	body = scrapeServiceMetrics(t, metrics)
	if !strings.Contains(body, `trainpilot_control_stop_obligations{stage="grace_or_off"} 0`) {
		t.Fatal("completed obligation remains")
	}
	if _, err := db.DB.ExecContext(ctx, "ALTER TABLE control_leases RENAME TO inaccessible_leases"); err != nil {
		t.Fatal(err)
	}
	if err := control.Sweep(ctx); !errors.Is(err, ErrStorageUnavailable) {
		t.Fatalf("storage fault: %v", err)
	}
	body = scrapeServiceMetrics(t, metrics)
	for _, sample := range []string{`trainpilot_control_inventory_available 0`, `trainpilot_control_storage_inhibited 1`, `trainpilot_safety_operations_total{operation="storage_stop",result="success"} 1`} {
		if !strings.Contains(body, sample) {
			t.Fatalf("missing sample %s", sample)
		}
	}
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "trainpilot_safety_operations_total") || strings.HasPrefix(line, "trainpilot_control_stop_obligations") || strings.HasPrefix(line, "trainpilot_control_inventory_available") || strings.HasPrefix(line, "trainpilot_control_storage_inhibited") || strings.HasPrefix(line, "trainpilot_build_info") {
			t.Log(line)
		}
	}
	authSvc, _, _, _ := newAuthFixture(t, time.Minute, time.Hour)
	authSvc.SetMetrics(metrics)
	pair, err := authSvc.Login(ctx, "alice", "correct-horse-1", "client", "Client", "test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := authSvc.Refresh(ctx, pair.RefreshToken); err != nil {
		t.Fatal(err)
	}
	if _, err := authSvc.Refresh(ctx, pair.RefreshToken); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Fatal("old token accepted")
	}
	body = scrapeServiceMetrics(t, metrics)
	if !strings.Contains(body, `trainpilot_auth_operations_total{operation="refresh",result="invalid_refresh_token"} 1`) {
		t.Fatal("rotation rejection metric missing")
	}
	if strings.Contains(body, pair.RefreshToken) || strings.Contains(body, pair.SessionID) {
		t.Fatal("sensitive high-cardinality metric")
	}
}

func TestFeedbackAgeAndStalenessMetrics(t *testing.T) {
	f := newOccupancyTestFixture(t, []model.OccupancyProvider{occupancyProvider("camera", 10, true, time.Second)}, []model.OccupancySensorMapping{occupancyMapping("camera", "unique-sensor", "block-a")})
	metrics := observability.New(":memory:")
	f.service.SetMetrics(metrics)
	observeOccupancy(t, f.service, "camera", "unique-sensor", model.OccupancyFree, 1, nil)
	f.clock.Advance(3 * time.Second)
	if err := f.service.Recompute(context.Background()); err != nil {
		t.Fatal(err)
	}
	body := scrapeServiceMetrics(t, metrics)
	if !strings.Contains(body, `trainpilot_feedback_last_observation_age_seconds{provider="other"} 3`) {
		t.Fatal("feedback age missing")
	}
	if !strings.Contains(body, `trainpilot_occupancy_source_stale{required="true"} 1`) {
		t.Fatal("required source not stale")
	}
	if strings.Contains(body, "unique-sensor") {
		t.Fatal("sensor ID used as a metric label")
	}
}
