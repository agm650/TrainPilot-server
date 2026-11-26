package api

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/client"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/station/simulator"
)

func requireSignalHTTPError(t *testing.T, err error, status int) {
	t.Helper()
	var p *client.HTTPError
	if !errors.As(err, &p) || p.StatusCode != status || p.Problem == nil {
		t.Fatalf("error=%v want status=%d", err, status)
	}
}

func TestSignalConfigurationCRUDAndManualDark(t *testing.T) {
	f, runtime := newSignalHTTPFixture(t)
	ctx := context.Background()
	c := f.administrator
	presets, err := f.viewer.SignalProfilePresets(ctx)
	if err != nil || len(presets) != 2 {
		t.Fatal(presets, err)
	}
	decoderPresets, err := f.viewer.SignalDecoderProfilePresets(ctx)
	if err != nil || len(decoderPresets) != 1 || decoderPresets[0].AspectCodes["DARK"] != 3 {
		t.Fatal(decoderPresets, err)
	}
	items, err := f.viewer.SignalDecoderProfiles(ctx)
	if err != nil || items == nil || len(items) != 0 {
		t.Fatal(items, err)
	}
	d := decoderPresets[0]
	if _, err := c.CreateSignalDecoderProfile(ctx, d); err != nil {
		t.Fatal(err)
	}
	_, err = c.CreateSignalDecoderProfile(ctx, d)
	requireSignalHTTPError(t, err, 409)
	p := model.SNCFBAL3WithDarkProfile()
	if _, err := c.CreateSignalProfile(ctx, p); err != nil {
		t.Fatal(err)
	}
	p.Name = "Custom displayed name"
	if _, err := c.UpdateSignalProfile(ctx, p); err != nil {
		t.Fatal(err)
	}
	loaded, err := f.viewer.SignalProfile(ctx, p.ID)
	if err != nil || loaded.Name != p.Name {
		t.Fatal(loaded, err)
	}
	_, err = c.CreateSignalProfile(ctx, p)
	requireSignalHTTPError(t, err, 409)
	_, err = c.Do(ctx, http.MethodPut, "/api/v1/signal-profiles/mismatch", p, nil)
	requireSignalHTTPError(t, err, 400)
	missing := p
	missing.ID = "missing"
	_, err = c.UpdateSignalProfile(ctx, missing)
	requireSignalHTTPError(t, err, 404)
	_, err = c.Do(ctx, http.MethodPost, "/api/v1/signal-decoder-profiles", map[string]any{"id": "invalid", "name": "invalid", "aspectCodes": map[string]int{"STOP": 0}, "extra": true}, nil)
	requireSignalHTTPError(t, err, 400)
	// Referenced logical profiles cannot be removed.
	requireSignalHTTPError(t, c.DeleteSignalProfile(ctx, model.SignalProfileSNCFBAL3), 409)
	old, err := c.Signal(ctx, "s1")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteSignal(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	if len(runtime.Signals()) != 0 {
		t.Fatal("deleted signal remains in runtime")
	}
	if err := c.DeleteSignalProfile(ctx, model.SignalProfileSNCFBAL3); err != nil {
		t.Fatal(err)
	}
	v := old.Definition
	v.ProfileID = p.ID
	v.Endpoint = model.SignalEndpoint{Kind: model.SignalEndpointDCCExtended, LinearAddress: 10, DecoderProfileID: d.ID, AspectBindings: map[model.SignalAspectID]string{"S": "STOP", "A": "WARNING", "VL": "CLEAR", "DARK": "DARK"}}
	created, err := c.CreateSignal(ctx, v)
	if err != nil || created.Endpoint.AspectCodes["VL"] != 1 || created.Endpoint.AspectCodes["A"] != 2 {
		t.Fatal(created, err)
	}
	v = created
	_, err = c.CreateSignal(ctx, v)
	requireSignalHTTPError(t, err, 409)
	bad := v
	bad.ID = "missing"
	bad.Endpoint.LinearAddress = 11
	_, err = c.UpdateSignal(ctx, bad)
	requireSignalHTTPError(t, err, 404)
	bad = v
	bad.Endpoint.AspectCodes = map[model.SignalAspectID]int{"S": 99}
	_, err = c.UpdateSignal(ctx, bad)
	requireSignalHTTPError(t, err, 400)
	d.AspectCodes["STOP"] = 20
	_, err = c.UpdateSignalDecoderProfile(ctx, d)
	requireSignalHTTPError(t, err, 409)
	requireSignalHTTPError(t, c.DeleteSignalDecoderProfile(ctx, d.ID), 409)
	d.ID = "CLONE"
	if _, err := c.CreateSignalDecoderProfile(ctx, d); err != nil {
		t.Fatal(err)
	}
	view := model.EmptyLayoutPresentation()
	view.Signals = []model.LayoutSignalPosition{{SignalID: "s1", X: 50, Y: 75, RotationDegrees: 90}}
	if err := f.db.ReplaceLayoutPresentation(ctx, view); err != nil {
		t.Fatal(err)
	}
	v.Endpoint.DecoderProfileID = d.ID
	v.Endpoint.AspectCodes = nil
	updated, err := c.UpdateSignal(ctx, v)
	if err != nil || updated.Endpoint.AspectCodes["S"] != 20 {
		t.Fatal(updated, err)
	}
	persisted, err := f.db.Signal(ctx, "s1")
	if err != nil || persisted.Endpoint.DecoderProfileID != "CLONE" || persisted.Placement != old.Definition.Placement {
		t.Fatal(persisted, err)
	}
	retained, err := f.db.GetLayoutPresentation(ctx)
	if err != nil || len(retained.Signals) != 1 || retained.Signals[0].X != 50 {
		t.Fatal(retained, err)
	}
	waitForAPISignal(t, runtime, func(s model.SignalState) bool {
		return s.CommandedAspect != nil && *s.CommandedAspect == "S" && !s.Pending
	})
	if err := f.occupancy.Observe(ctx, model.OccupancyObservation{ProviderID: "external", SensorID: "one", State: model.OccupancyFree, Sequence: 1, ObservedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := f.dispatcher.SetSignalAspect(ctx, "s1", "DARK"); err != nil {
		t.Fatal(err)
	}
	state, _ := runtime.State("s1")
	if state.CommandedAspect == nil || *state.CommandedAspect != "DARK" || state.ReportQuality != nil && *state.ReportQuality == station.AccessoryReportPhysical {
		t.Fatal(state)
	}
	if err := f.dispatcher.SetSignalMode(ctx, "s1", model.SignalModeAutomatic); err != nil {
		t.Fatal(err)
	}
	requireClientProblem(t, f.dispatcher.SetSignalAspect(ctx, "s1", "DARK"), 409, "signal_manual_mode_required")
	if err := c.DeleteSignal(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteSignalProfile(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteSignalDecoderProfile(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	_, err = c.SignalDecoderProfile(ctx, d.ID)
	requireSignalHTTPError(t, err, 404)
	requireSignalHTTPError(t, c.DeleteSignal(ctx, "s1"), 404)
}

func TestSignalConfigurationPermissionsBeforeAnyMutationOrHardware(t *testing.T) {
	f, _ := newSignalHTTPFixture(t)
	ctx := context.Background()
	before := len(f.simulator.ExtendedAccessoryCommands())
	for _, c := range []*client.Client{f.viewer, f.dispatcher, f.sensor, client.New(f.server.URL)} {
		status := 403
		if c.AccessToken == "" {
			status = 401
		}
		for _, base := range []string{"signals", "signal-profiles", "signal-decoder-profiles"} {
			for _, method := range []string{"POST", "PUT", "DELETE"} {
				path := "/api/v1/" + base
				if method != "POST" {
					path += "/s1"
				}
				_, err := c.Do(ctx, method, path, map[string]string{}, nil)
				requireSignalHTTPError(t, err, status)
			}
		}
	}
	if len(f.simulator.ExtendedAccessoryCommands()) != before {
		t.Fatal("permission denial affected hardware")
	}
	if len(f.api.signals.Load().Signals()) != 1 {
		t.Fatal("permission denial changed runtime")
	}
}

func TestSignalEndpointRetirementFailureRetainsOldConfiguration(t *testing.T) {
	f, runtime := newSignalHTTPFixture(t)
	ctx := context.Background()
	if err := f.occupancy.Observe(ctx, model.OccupancyObservation{ProviderID: "external", SensorID: "one", State: model.OccupancyFree, Sequence: 1, ObservedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := f.dispatcher.SetSignalAspect(ctx, "s1", "VL"); err != nil {
		t.Fatal(err)
	}
	previous, err := f.administrator.Signal(ctx, "s1")
	if err != nil {
		t.Fatal(err)
	}
	next := previous.Definition
	next.Endpoint.LinearAddress = 2
	if err := f.simulator.SetOperationFault(simulator.OpExtendedAccessory, simulator.OperationFault{Error: errors.New("private transport failure"), Remaining: 1}); err != nil {
		t.Fatal(err)
	}
	_, err = f.administrator.UpdateSignal(ctx, next)
	requireClientProblem(t, err, 503, "signal_unavailable")
	stored, err := f.db.Signal(ctx, "s1")
	if err != nil || stored.Endpoint.LinearAddress != 1 {
		t.Fatal("old endpoint was abandoned", stored, err)
	}
	for _, command := range f.simulator.ExtendedAccessoryCommands() {
		if command.Command.Address == 2 {
			t.Fatal("new endpoint used after failed stop")
		}
	}
	if _, err := f.administrator.UpdateSignal(ctx, next); err != nil {
		t.Fatal(err)
	}
	waitForAPISignal(t, runtime, func(s model.SignalState) bool {
		return s.CommandedAspect != nil && *s.CommandedAspect == "S" && !s.Pending
	})
	commands := f.simulator.ExtendedAccessoryCommands()
	oldStop, newStop := -1, -1
	for i, c := range commands {
		if c.Command.Address == 1 && c.Command.Aspect == 0 {
			oldStop = i
		}
		if c.Command.Address == 2 && newStop < 0 {
			newStop = i
		}
	}
	if oldStop < 0 || newStop <= oldStop {
		t.Fatal("new endpoint used before old stop", commands)
	}
	if err := f.administrator.SetTrackPower(ctx, false); err != nil {
		t.Fatal(err)
	}
	requireClientProblem(t, f.administrator.DeleteSignal(ctx, "s1"), 503, "signal_unavailable")
	if _, err := f.db.Signal(ctx, "s1"); err != nil {
		t.Fatal("unavailable endpoint was deleted", err)
	}
}
