package api

import (
	"context"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station"
)

func TestComplexSignalAPIValidatesDecoderAndPreservesManualSemantics(t *testing.T) {
	f, runtime := newSignalHTTPFixture(t)
	ctx := context.Background()
	c := f.administrator
	old, err := c.Signal(ctx, "s1")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteSignal(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	p := model.Decorative9Profile()
	p.Targets = append(p.Targets, model.SignalTarget{ID: "second"})
	p.Lights[8].TargetID = "second"
	p.Aspects[1].Indications[8].State = model.SignalLightFlashing
	created, err := c.CreateSignalProfile(ctx, p)
	if err != nil || created.Lights[8].Position == nil {
		t.Fatal(created, err)
	}
	bad := model.NormalizeSignalProfile(p)
	bad.Aspects[1].Indications[0].LightID = "unknown"
	_, err = c.UpdateSignalProfile(ctx, bad)
	requireSignalHTTPError(t, err, 400)
	d := model.SignalDecoderProfile{ID: "nine", Name: "Decoder", AspectCodes: map[string]int{"off": 3, "all": 27}, Capabilities: &model.SignalDecoderCapabilities{MaxLights: 8, MaxTargets: 2, Flashing: true}}
	if _, err := c.CreateSignalDecoderProfile(ctx, d); err != nil {
		t.Fatal(err)
	}
	v := old.Definition
	v.ProfileID, v.FallbackAspect = p.ID, p.FallbackAspect
	v.Downstream.Aspect = p.FallbackAspect
	v.Endpoint = model.SignalEndpoint{Kind: model.SignalEndpointDCCExtended, LinearAddress: 10, DecoderProfileID: d.ID, AspectBindings: map[model.SignalAspectID]string{"DARK": "off", "ALL": "all"}}
	_, err = c.CreateSignal(ctx, v)
	requireSignalHTTPError(t, err, 400)
	d.Capabilities.MaxLights = 9
	if _, err := c.UpdateSignalDecoderProfile(ctx, d); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateSignal(ctx, v); err != nil {
		t.Fatal(err)
	}
	d.Capabilities.Flashing = false
	_, err = c.UpdateSignalDecoderProfile(ctx, d)
	requireSignalHTTPError(t, err, 409)
	waitForAPISignal(t, runtime, func(v model.SignalState) bool {
		return v.CommandedAspect != nil && *v.CommandedAspect == "DARK" && !v.Pending
	})
	if err := f.occupancy.Observe(ctx, model.OccupancyObservation{ProviderID: "external", SensorID: "one", State: model.OccupancyFree, Sequence: 1, ObservedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := f.dispatcher.SetSignalAspect(ctx, "s1", "ALL"); err != nil {
		t.Fatal(err)
	}
	state, _ := runtime.State("s1")
	if state.ReportQuality != nil && *state.ReportQuality == station.AccessoryReportPhysical {
		t.Fatal("invented physical confirmation", state)
	}
	requireSignalHTTPError(t, f.dispatcher.SetSignalMode(ctx, "s1", model.SignalModeAutomatic), 409)
	requireSignalHTTPError(t, f.dispatcher.SetSignalAspect(ctx, "s1", "UNDECLARED"), 400)
}
