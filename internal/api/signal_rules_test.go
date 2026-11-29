package api

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
)

func TestSignalPresetInstantiationAndClientStyleDoNotAffectOtherSignals(t *testing.T) {
	f, runtime := newSignalHTTPFixture(t)
	ctx := context.Background()
	c := f.administrator
	old, err := c.Signal(ctx, "s1")
	if err != nil {
		t.Fatal(err)
	}
	owned, err := c.UpdateSignal(ctx, old.Definition)
	if err != nil {
		t.Fatal(err)
	}
	if owned.ProfileID == old.Definition.ProfileID || owned.ProfileID != model.SignalInstanceProfileID("s1") {
		t.Fatal("preset was not instantiated", owned)
	}
	p, err := c.SignalProfile(ctx, owned.ProfileID)
	if err != nil || p.OwnerSignalID != "s1" || p.SourceProfileID != model.SignalProfileSNCFBAL3 {
		t.Fatal(p, err)
	}
	waitForAPISignal(t, runtime, func(v model.SignalState) bool {
		return !v.Pending && v.CommandedAspect != nil && *v.CommandedAspect == "S"
	})
	if err := f.occupancy.Observe(ctx, model.OccupancyObservation{ProviderID: "external", SensorID: "one", State: model.OccupancyFree, Sequence: 1, ObservedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := f.dispatcher.SetSignalAspect(ctx, "s1", "VL"); err != nil {
		t.Fatal(err)
	}
	start := len(f.simulator.ExtendedAccessoryCommands())
	p.ClientPresentation = &model.SignalClientPresentation{Schema: "example/signal-visuals/v1", Data: json.RawMessage(`{"theme":"custom","aspects":{"VL":"client-rendered"}}`)}
	_, err = f.viewer.UpdateSignalProfile(ctx, p)
	requireSignalHTTPError(t, err, 403)
	if _, err := c.UpdateSignalProfile(ctx, p); err != nil {
		t.Fatal(err)
	}
	v, _ := runtime.State("s1")
	if v.DesiredAspect != "VL" || v.CommandedAspect == nil || *v.CommandedAspect != "VL" || len(f.simulator.ExtendedAccessoryCommands()) != start {
		t.Fatal("client style changed DCC state", v)
	}
	template, err := c.SignalProfile(ctx, model.SignalProfileSNCFBAL3)
	if err != nil {
		t.Fatal(err)
	}
	template.Aspects[0].Name = "Changed default label"
	if _, err := c.UpdateSignalProfile(ctx, template); err != nil {
		t.Fatal(err)
	}
	copy, err := c.SignalProfile(ctx, owned.ProfileID)
	if err != nil || copy.Aspects[0].Name == template.Aspects[0].Name {
		t.Fatal("template mutation reached the instance", copy, err)
	}
	if err := c.DeleteSignalProfile(ctx, model.SignalProfileSNCFBAL3); err != nil {
		t.Fatal("source template remains operationally referenced", err)
	}
	payload, err := f.api.snapshotConfiguration(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(payload.SignalProfiles) != 1 || payload.SignalProfiles[0].ClientPresentation == nil || payload.Signals[0].Definition.ProfileID != owned.ProfileID {
		t.Fatal("snapshot lost owned style", payload.SignalProfiles)
	}
	other := owned
	other.ID = "s2"
	other.Placement.EntryNodeID = "b"
	other.Endpoint.LinearAddress = 2
	_, err = c.CreateSignal(ctx, other)
	requireSignalHTTPError(t, err, 409)
	if err := c.DeleteSignal(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	_, err = c.SignalProfile(ctx, owned.ProfileID)
	requireSignalHTTPError(t, err, 404)
}

func TestSignalInlineBusinessConfigurationIsAtomic(t *testing.T) {
	f, runtime := newSignalHTTPFixture(t)
	ctx := context.Background()
	c := f.administrator
	old, err := c.Signal(ctx, "s1")
	if err != nil {
		t.Fatal(err)
	}
	zero := 0
	p := model.SignalProfile{ID: "custom", Name: "Custom business aspects", RuleSetID: model.SignalRuleSetDeclarative, FallbackAspect: "stop", Aspects: []model.SignalAspect{{ID: "stop", Name: "Stop", Role: model.SignalRoleStop}, {ID: "go", Name: "Go", Role: model.SignalRoleProceed}}, SelectionRules: &model.SignalSelectionRules{SchemaVersion: 1, FallbackAspectID: "stop", Rules: []model.SignalSelectionRule{{ID: "free", AspectID: "go", When: model.SignalCondition{Type: "block.occupancy", Target: &model.SignalConditionTarget{Offset: &zero}, Equals: "free"}}}}}
	d := old.Definition
	d.ProfileID = p.ID
	d.ProfileConfiguration = &p
	d.FallbackAspect = "stop"
	d.Downstream.Aspect = "stop"
	d.Mode = model.SignalModeAutomatic
	d.Endpoint.AspectCodes = map[model.SignalAspectID]int{"stop": 0, "go": 16}
	created, err := c.UpdateSignal(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	if created.ProfileConfiguration != nil || created.ProfileID != model.SignalInstanceProfileID("s1") {
		t.Fatal("inline input leaked to stored definition", created)
	}
	waitForAPISignal(t, runtime, func(v model.SignalState) bool {
		return !v.Pending && v.CommandedAspect != nil && *v.CommandedAspect == "stop"
	})
	if err := f.occupancy.Observe(ctx, model.OccupancyObservation{ProviderID: "external", SensorID: "one", State: model.OccupancyFree, Sequence: 1, ObservedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	waitForAPISignal(t, runtime, func(v model.SignalState) bool {
		return !v.Pending && v.CommandedAspect != nil && *v.CommandedAspect == "go"
	})
	instance, err := c.SignalProfile(ctx, created.ProfileID)
	if err != nil {
		t.Fatal(err)
	}
	instance.Aspects = append(instance.Aspects, model.SignalAspect{ID: "extra", Name: "Extra", Role: model.SignalRoleOther, ManualOnly: true})
	created.ProfileConfiguration = &instance
	_, err = c.UpdateSignal(ctx, created)
	requireSignalHTTPError(t, err, 400)
	unchanged, err := c.SignalProfile(ctx, created.ProfileID)
	if err != nil || len(unchanged.Aspects) != 2 {
		t.Fatal("failed atomic update changed the profile", unchanged, err)
	}
	created.Endpoint.AspectCodes["extra"] = 27
	if _, err := c.UpdateSignal(ctx, created); err != nil {
		t.Fatal(err)
	}
	updated, err := c.SignalProfile(ctx, created.ProfileID)
	if err != nil || len(updated.Aspects) != 3 {
		t.Fatal(updated, err)
	}
}
