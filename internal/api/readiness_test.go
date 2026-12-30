package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/sqlite"
)

func TestReadinessDistinguishesDatabaseWorkerAndStationState(t *testing.T) {
	f := newDetailedHTTPFixture(t)
	ctx := context.Background()
	status := func(path string) int {
		recorder := httptest.NewRecorder()
		f.api.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		return recorder.Code
	}
	if status("/healthz") != 200 || status("/readyz") != 503 {
		t.Fatal("startup readiness must wait for the control worker")
	}
	f.control.Start()
	defer f.control.Close()
	deadline := time.Now().Add(2 * time.Second)
	for status("/readyz") != 200 {
		if time.Now().After(deadline) {
			t.Fatal("workers did not become ready")
		}
		time.Sleep(time.Millisecond)
	}
	if err := f.control.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if !f.api.ManagementReadySnapshot() {
		t.Fatal("management metric did not reflect successful probes")
	}
	if err := f.simulator.Close(); err != nil {
		t.Fatal(err)
	}
	if status("/readyz") != 200 {
		t.Fatal("station offline prevented management")
	}
	if err := f.occupancy.SetProviderAvailable(ctx, "simulator", false); err != nil {
		t.Fatal(err)
	}
	if status("/readyz") != 200 {
		t.Fatal("feedback loss prevented management")
	}

	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		done <- f.db.DB.WithTransaction(ctx, func(*sqlite.Tx) error {
			close(entered)
			<-release
			return nil
		})
	}()
	<-entered
	start := time.Now()
	got := status("/readyz")
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got != 503 || time.Since(start) > time.Second {
		t.Fatalf("readiness probe failed its bound: %d", got)
	}
	if status("/healthz") != 200 || status("/readyz") != 200 {
		t.Fatal("readiness did not recover")
	}
	if _, err := f.db.DB.ExecContext(ctx, "PRAGMA query_only=ON"); err != nil {
		t.Fatal(err)
	}
	if status("/healthz") != 200 || status("/readyz") != 503 || f.api.ManagementReadySnapshot() {
		t.Fatal("read-only database did not affect management readiness")
	}
	if _, err := f.db.DB.ExecContext(ctx, "PRAGMA query_only=OFF"); err != nil {
		t.Fatal(err)
	}
	if status("/readyz") != 200 || !f.api.ManagementReadySnapshot() {
		t.Fatal("readiness did not recover after writes were restored")
	}
	f.control.Close()
	if status("/readyz") != 503 {
		t.Fatal("stopped worker reported ready")
	}
	f.api.SetShuttingDown()
	if status("/healthz") != 200 || status("/readyz") != 503 {
		t.Fatal("shutdown readiness incorrect")
	}
}

func TestCriticalAuditRecordsActorAndOutcome(t *testing.T) {
	f := newDetailedHTTPFixture(t)
	ctx := context.Background()
	if err := f.dispatcher.EmergencyStop(ctx); err != nil {
		t.Fatal(err)
	}
	if err := f.viewer.EmergencyStop(ctx); err == nil {
		t.Fatal("viewer STOP unexpectedly authorized")
	}
	deadline := time.Now().Add(time.Second)
	for {
		stats := f.db.AuditStats()
		if stats.Queued == stats.Written && stats.Failed == 0 && stats.Dropped == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("audit incomplete: %+v", stats)
		}
		time.Sleep(time.Millisecond)
	}
	var succeeded, denied int
	if err := f.db.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_events WHERE action='track.emergency_stop' AND actor_type='user' AND actor_id<>'' AND json_extract(details_json,'$.result')='success'`).Scan(&succeeded); err != nil {
		t.Fatal(err)
	}
	if err := f.db.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_events WHERE action='track.emergency_stop' AND actor_type='user' AND actor_id<>'' AND json_extract(details_json,'$.result')='denied'`).Scan(&denied); err != nil {
		t.Fatal(err)
	}
	if succeeded != 1 || denied != 1 {
		t.Fatalf("audit STOP successes=%d denials=%d", succeeded, denied)
	}
	rows, err := f.db.DB.QueryContext(ctx, "SELECT details_json FROM audit_events")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var details string
		if err := rows.Scan(&details); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(details, f.dispatcher.AccessToken) || strings.Contains(details, f.viewer.AccessToken) || strings.Contains(details, "correct-horse-1") {
			t.Fatal("secret found in persistent audit")
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

func TestAnonymousHTTPFailuresProduceBoundedAudit(t *testing.T) {
	f := newDetailedHTTPFixture(t)
	for i := range 1000 {
		request := httptest.NewRequest(http.MethodGet, "/api/v1/locomotives", nil)
		if i%2 == 0 {
			request.Header.Set("Authorization", "Bearer invalid-review-token")
		}
		response := httptest.NewRecorder()
		f.api.Handler().ServeHTTP(response, request)
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("anonymous request status=%d", response.Code)
		}
	}
	if stats := f.db.AuditStats(); stats.Aggregated != 999 || stats.Dropped != 0 {
		t.Fatalf("anonymous audit stats: %+v", stats)
	}
	if err := f.dispatcher.EmergencyStop(context.Background()); err != nil {
		t.Fatal(err)
	}
}
