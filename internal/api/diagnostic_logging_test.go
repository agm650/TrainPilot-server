package api

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/observability"
)

func TestEmergencyStopDiagnosticCorrelation(t *testing.T) {
	f := newDetailedHTTPFixture(t)
	var sink bytes.Buffer
	log := observability.NewDiagnosticLog(&sink, "json", slog.LevelInfo)
	f.api.SetLogger(log.Logger)
	f.control.SetLogger(log.Logger)
	metrics := observability.New(":memory:")
	f.control.SetMetrics(metrics)
	f.api.metrics = metrics
	request := httptest.NewRequest(http.MethodPost, "/api/v1/emergency-stop?secret=sentinel-query", nil)
	request.Header.Set("Authorization", "Bearer "+f.dispatcher.AccessToken)
	request.Header.Set("X-Request-ID", "sentinel-untrusted")
	response := httptest.NewRecorder()
	started := time.Now()
	f.api.Handler().ServeHTTP(response, request)
	elapsed := time.Since(started)
	if response.Code != http.StatusNoContent || !f.simulator.Snapshot().EmergencyStop {
		t.Fatalf("STOP result: HTTP %d", response.Code)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := log.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sink.String(), f.dispatcher.AccessToken) || strings.Contains(sink.String(), "sentinel-") {
		t.Fatal("request credentials or caller supplied identifier were logged")
	}
	recorder := httptest.NewRecorder()
	metrics.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if !strings.Contains(recorder.Body.String(), `trainpilot_safety_completion_seconds_count{operation="emergency_stop",result="success"} 1`) {
		t.Fatal("end-to-end STOP timing missing")
	}
	t.Logf("HTTP emergency stop completed in %v", elapsed)
	var operationID string
	states := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(sink.String()), "\n") {
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatal(err)
		}
		id, ok := record["operation_id"].(string)
		if !ok || id == "" {
			t.Fatal("missing generated operation identifier")
		}
		if operationID == "" {
			operationID = id
		}
		if id != operationID {
			t.Fatal("correlation lost between API and driver")
		}
		component := record["component"].(string)
		phase := record["phase"].(string)
		states[component+"/"+phase] = true
	}
	t.Logf("simulator diagnostic reference:\n%s", sink.String())
	for _, state := range []string{"api/requested", "api/result", "control/requested", "control/result", "station/requested", "station/result"} {
		if !states[state] {
			t.Fatalf("missing log phase %s", state)
		}
	}
}
