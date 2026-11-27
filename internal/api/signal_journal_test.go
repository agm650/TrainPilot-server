package api

import (
	"context"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/client"
	"github.com/agm650/TrainPilot-server/internal/model"
)

func TestSignalJournalRESTAndPermissions(t *testing.T) {
	f, runtime := newSignalHTTPFixture(t)
	ctx := context.Background()
	entries, err := f.viewer.SignalJournal(ctx, "s1")
	if err != nil || entries == nil || len(entries) == 0 {
		t.Fatal(entries, err)
	}
	_, err = f.sensor.SignalJournal(ctx, "s1")
	requireClientProblem(t, err, 403, "permission_denied")
	_, err = client.New(f.server.URL).SignalJournal(ctx, "s1")
	requireClientProblem(t, err, 401, "missing_token")
	_, err = f.viewer.SignalJournal(ctx, "missing")
	requireClientProblem(t, err, 404, "signal_not_found")
	if err := f.occupancy.Observe(ctx, model.OccupancyObservation{ProviderID: "external", SensorID: "one", State: model.OccupancyFree, Sequence: 1, ObservedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := f.dispatcher.SetSignalAspect(ctx, "s1", "VL"); err != nil {
		t.Fatal(err)
	}
	entries, err = f.viewer.SignalJournal(ctx, "s1")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	var previous uint64
	for _, entry := range entries {
		if entry.Sequence <= previous || entry.Timestamp.IsZero() {
			t.Fatal("invalid causal ordering", entry)
		}
		previous = entry.Sequence
		if entry.Kind == "commanded" && entry.Aspect == "VL" && entry.Reason == "manual_command" && entry.ProtectedOccupancy == model.OccupancyFree {
			found = true
		}
	}
	if !found {
		t.Fatal("manual command missing from journal", entries)
	}
	f.api.SetSignalService(nil)
	entries, err = f.viewer.SignalJournal(ctx, "s1")
	if err != nil || entries == nil || len(entries) != 0 {
		t.Fatal("controller-less read must remain passive", entries, err)
	}
	f.api.SetSignalService(runtime)
}
