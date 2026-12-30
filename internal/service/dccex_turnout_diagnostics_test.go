package service

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/station/simulator"
	"github.com/agm650/TrainPilot-server/internal/store"
)

func TestDCCEXTurnoutDiagnosticsAreReadOnlyAndExposeLocalErrors(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.SeedDemo(ctx); err != nil {
		t.Fatal(err)
	}
	bindings, err := db.SyncDCCEXTurnoutBindings(ctx, "bench", nil)
	if err != nil {
		t.Fatal(err)
	}
	driver := &declaredManagerFixture{Simulator: simulator.New(), generation: 1}
	defer driver.Close()
	r := NewRailwayService(db, driver, events.New())
	if err := r.ConfigureDCCEXTurnouts("bench"); err != nil {
		t.Fatal(err)
	}
	r.declaredTurnoutErrors = map[int]error{bindings[0].ObjectID: errors.New("foreign object conflict")}
	out, err := r.DCCEXTurnoutDiagnostics(ctx, model.User{Role: model.RoleViewer})
	if err != nil || len(out.Bindings) != 1 || out.Bindings[0].State != "error" || out.Bindings[0].Reason == "" {
		t.Fatal(out, err)
	}
	if len(driver.created) != 0 {
		t.Fatal("diagnostic provisioned hardware")
	}
	if _, err := r.DCCEXTurnoutDiagnostics(ctx, model.User{}); !errors.Is(err, ErrPermissionDenied) {
		t.Fatal(err)
	}
}

func TestTurnoutIdenticalObservationsDoNotPublishTransitions(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	turnout := model.NewSimpleTurnout("a", "A", 10, "straight", "")
	if err := db.ImportLayout(ctx, model.LayoutDefinition{Turnouts: []model.Turnout{turnout}}, true); err != nil {
		t.Fatal(err)
	}
	driver := simulator.New()
	defer driver.Close()
	bus := events.New()
	r := NewRailwayService(db, driver, bus)
	persist := func(position string) {
		t.Helper()
		if err := r.persistTurnoutObservation(ctx, "a", position, station.AccessoryReportKnown, station.AccessoryReportStation); err != nil {
			t.Fatal(err)
		}
	}
	persist("straight")
	sequence := bus.CurrentSequence()
	for range 5 {
		persist("straight")
	}
	if bus.CurrentSequence() != sequence {
		t.Fatal("identical readback published a transition")
	}
	persist("diverging")
	if bus.CurrentSequence() != sequence+1 {
		t.Fatal("changed readback was not published exactly once")
	}
}

func TestDeclaredBindingLogsAreOptInAndDeduplicatedPerOutput(t *testing.T) {
	r := &RailwayService{}
	a := model.DCCEXTurnoutBinding{ObjectID: 1, LinearAddress: 10}
	b := model.DCCEXTurnoutBinding{ObjectID: 2, LinearAddress: 11}
	failure := errors.New("definition conflict")
	r.recordDeclaredBindingResult(a, failure) // Logging disabled.
	var out bytes.Buffer
	r.SetFeedbackLogger(slog.New(slog.NewTextHandler(&out, nil)))
	for range 3 {
		r.recordDeclaredBindingResult(a, failure)
		r.recordDeclaredBindingResult(b, failure)
	}
	if strings.Count(out.String(), "station.turnout.reconciliation") != 1 {
		t.Fatal(out.String())
	}
	r.recordDeclaredBindingResult(a, nil)
	if strings.Count(out.String(), "station.turnout.reconciliation") != 2 {
		t.Fatal("recovery was not logged", out.String())
	}
}
