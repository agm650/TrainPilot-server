package api

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/diagnostic"
	"github.com/agm650/TrainPilot-server/internal/model"
)

// Exercise the diagnostic against the actual authenticated API and service,
// retaining all protections rather than introducing a raw transport endpoint.
func TestSignalDiagnosticRetainsServerSafetyAndAuthorization(t *testing.T) {
	f, runtime := newSignalHTTPFixture(t)
	ctx := context.Background()
	o := diagnostic.Options{Driver: "simulator", Address: 1, Aspect: 16, Timeout: 5 * time.Second}
	var out bytes.Buffer
	run := func() error { out.Reset(); return diagnostic.RunServer(ctx, f.dispatcher, o, &out) }
	assertRecord := func(result string) {
		t.Helper()
		var record diagnostic.Record
		if err := json.Unmarshal(out.Bytes(), &record); err != nil || record.Result != result || record.PhysicalState != "unknown" {
			t.Fatal(record, err)
		}
	}
	o.DryRun = true
	before := len(f.simulator.ExtendedAccessoryCommands())
	if err := run(); err != nil {
		t.Fatal(err)
	}
	assertRecord("dry_run")
	if len(f.simulator.ExtendedAccessoryCommands()) != before {
		t.Fatal("dry-run dispatched a command")
	}
	o.DryRun = false
	requireClientProblem(t, run(), 409, "signal_unsafe")
	assertRecord("failed")
	requireClientProblem(t, diagnostic.RunServer(ctx, f.viewer, o, &out), 403, "permission_denied")
	if err := f.occupancy.Observe(ctx, model.OccupancyObservation{ProviderID: "external", SensorID: "one", State: model.OccupancyFree, Sequence: 1, ObservedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := run(); err != nil {
		t.Fatal(err)
	}
	assertRecord("dispatched")
	state, _ := runtime.State("s1")
	if state.CommandedAspect == nil || *state.CommandedAspect != "VL" || state.ReportQuality != nil && *state.ReportQuality == "physical" {
		t.Fatal(state)
	}
	if err := f.occupancy.Observe(ctx, model.OccupancyObservation{ProviderID: "external", SensorID: "one", State: model.OccupancyOccupied, Sequence: 2, ObservedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	requireClientProblem(t, run(), 409, "signal_unsafe")
	if err := f.dispatcher.SetSignalMode(ctx, "s1", model.SignalModeAutomatic); err != nil {
		t.Fatal(err)
	}
	requireClientProblem(t, run(), 409, "signal_manual_mode_required")
	if err := f.dispatcher.SetSignalMode(ctx, "s1", model.SignalModeManual); err != nil {
		t.Fatal(err)
	}
	if err := f.administrator.SetTrackPower(ctx, false); err != nil {
		t.Fatal(err)
	}
	requireClientProblem(t, run(), 503, "signal_unavailable")
}
