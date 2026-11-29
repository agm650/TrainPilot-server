package api

import (
	"context"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
)

func TestShuntingUsesExistingAspectAPIAndPermissions(t *testing.T) {
	f, runtime := newSignalHTTPFixture(t)
	ctx := context.Background()
	old, err := f.administrator.Signal(ctx, "s1")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.administrator.DeleteSignal(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	p := model.SNCFManoeuvre2Profile()
	if _, err := f.administrator.CreateSignalProfile(ctx, p); err != nil {
		t.Fatal(err)
	}
	d := old.Definition
	d.ProfileID, d.FallbackAspect = p.ID, p.FallbackAspect
	d.Downstream.Aspect = "Cv"
	d.Endpoint.AspectCodes = map[model.SignalAspectID]int{"Cv": 9, "M": 21}
	if _, err := f.administrator.CreateSignal(ctx, d); err != nil {
		t.Fatal(err)
	}
	waitForAPISignal(t, runtime, func(v model.SignalState) bool {
		return v.CommandedAspect != nil && *v.CommandedAspect == "Cv" && !v.Pending
	})
	if err := f.occupancy.Observe(ctx, model.OccupancyObservation{ProviderID: "external", SensorID: "one", State: model.OccupancyFree, Sequence: 1, ObservedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	requireSignalHTTPError(t, f.viewer.SetSignalAspect(ctx, "s1", "M"), 403)
	if err := f.dispatcher.SetSignalAspect(ctx, "s1", "M"); err != nil {
		t.Fatal(err)
	}
	if err := f.administrator.SetSignalAspect(ctx, "s1", "Cv"); err != nil {
		t.Fatal(err)
	}
	state, _ := runtime.State("s1")
	if state.DesiredAspect != "Cv" {
		t.Fatal(state)
	}
	requireSignalHTTPError(t, f.dispatcher.SetSignalMode(ctx, "s1", model.SignalModeAutomatic), 409)
}
