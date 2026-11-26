package api

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/topology"
)

type signalWireFrame struct {
	Type       string          `json:"type"`
	Sequence   uint64          `json:"sequence"`
	CapturedAt time.Time       `json:"capturedAt"`
	Payload    json.RawMessage `json:"payload"`
}

func awaitConfigurationEvent(t *testing.T, ws *testWebSocket, last *uint64, resource, id, operation string) {
	t.Helper()
	for {
		var e signalWireFrame
		ws.readJSON(t, &e)
		if e.Sequence <= *last {
			t.Fatal("duplicate/out-of-order event", e.Sequence, *last)
		}
		*last = e.Sequence
		if e.Type != "signal.configuration.changed" {
			continue
		}
		var p model.SignalConfigurationChanged
		if err := json.Unmarshal(e.Payload, &p); err != nil {
			t.Fatal(err)
		}
		if p.Resource != resource || p.ID != id || p.Operation != operation {
			t.Fatal(p)
		}
		return
	}
}

func requestSignalSnapshot(t *testing.T, ws *testWebSocket) systemSnapshot {
	t.Helper()
	ws.writeJSON(t, map[string]any{"type": "client.snapshot_request"})
	for {
		var frame signalWireFrame
		ws.readJSON(t, &frame)
		if frame.Type != "system.snapshot" {
			continue
		}
		var payload systemSnapshotPayload
		if err := json.Unmarshal(frame.Payload, &payload); err != nil {
			t.Fatal(err)
		}
		return systemSnapshot{Type: frame.Type, Sequence: frame.Sequence, CapturedAt: frame.CapturedAt, Payload: payload}
	}
}

func TestSignalConfigurationWebSocketCRUDSnapshotsAndReconnect(t *testing.T) {
	f, _ := newSignalHTTPFixture(t)
	ctx := context.Background()
	ws := dialTestWebSocket(t, f.server.URL, f.viewer.AccessToken)
	defer ws.close()
	initial := readTestSnapshot(t, ws)
	if initial.Payload.SignalDecoderProfiles == nil || len(initial.Payload.SignalDecoderProfiles) != 0 {
		t.Fatal(initial)
	}
	last := initial.Sequence
	d := model.ATtiny85TargetAProfile()
	if _, err := f.administrator.CreateSignalDecoderProfile(ctx, d); err != nil {
		t.Fatal(err)
	}
	awaitConfigurationEvent(t, ws, &last, "signal-decoder-profiles", d.ID, "created")
	p := model.SNCFBAL3WithDarkProfile()
	if _, err := f.administrator.CreateSignalProfile(ctx, p); err != nil {
		t.Fatal(err)
	}
	awaitConfigurationEvent(t, ws, &last, "signal-profiles", p.ID, "created")
	p.Name = "Renamed signalling profile"
	if _, err := f.administrator.UpdateSignalProfile(ctx, p); err != nil {
		t.Fatal(err)
	}
	awaitConfigurationEvent(t, ws, &last, "signal-profiles", p.ID, "updated")
	item, err := f.viewer.Signal(ctx, "s1")
	if err != nil {
		t.Fatal(err)
	}
	v := item.Definition
	v.ProfileID = p.ID
	v.Endpoint.DecoderProfileID = d.ID
	v.Endpoint.AspectCodes = nil
	v.Endpoint.AspectBindings = map[model.SignalAspectID]string{"S": "STOP", "A": "WARNING", "VL": "CLEAR", "DARK": "DARK"}
	v, err = f.administrator.UpdateSignal(ctx, v)
	if err != nil {
		t.Fatal(err)
	}
	awaitConfigurationEvent(t, ws, &last, "signals", "s1", "updated")
	fresh := requestSignalSnapshot(t, ws)
	if fresh.Sequence < last || len(fresh.Payload.SignalDecoderProfiles) != 1 || len(fresh.Payload.Signals) != 1 || fresh.Payload.Signals[0].Definition.Endpoint.DecoderProfileID != d.ID {
		t.Fatal(fresh)
	}
	if fresh.Payload.Signals[0].State.ReportQuality != nil && *fresh.Payload.Signals[0].State.ReportQuality == "physical" {
		t.Fatal("snapshot manufactured physical feedback")
	}
	last = fresh.Sequence
	d.Name = "Renamed hardware profile"
	if _, err := f.administrator.UpdateSignalDecoderProfile(ctx, d); err != nil {
		t.Fatal(err)
	}
	awaitConfigurationEvent(t, ws, &last, "signal-decoder-profiles", d.ID, "updated")
	ch, _, unsubscribe := f.bus.SubscribeTypesWithOverflow(16, "signal.configuration.changed")
	if _, err := f.administrator.UpdateSignalDecoderProfile(ctx, d); err != nil {
		t.Fatal(err)
	}
	select {
	case event := <-ch:
		t.Fatal("identical PUT emitted duplicate configuration", event)
	default:
	}
	d.AspectCodes["STOP"] = 20
	_, err = f.administrator.UpdateSignalDecoderProfile(ctx, d)
	requireSignalHTTPError(t, err, 409)
	select {
	case event := <-ch:
		t.Fatal("failed transaction emitted configuration", event)
	default:
	}
	unsubscribe()
	d.ID = "CLONED_FOR_TEST"
	if _, err := f.administrator.CreateSignalDecoderProfile(ctx, d); err != nil {
		t.Fatal(err)
	}
	awaitConfigurationEvent(t, ws, &last, "signal-decoder-profiles", d.ID, "created")
	v.Endpoint.DecoderProfileID = d.ID
	v.Endpoint.AspectCodes = nil
	if _, err := f.administrator.UpdateSignal(ctx, v); err != nil {
		t.Fatal(err)
	}
	awaitConfigurationEvent(t, ws, &last, "signals", "s1", "updated")
	ws.close()
	reconnected := dialTestWebSocket(t, f.server.URL, f.viewer.AccessToken)
	defer reconnected.close()
	current := readTestSnapshot(t, reconnected)
	if current.Sequence < last || len(current.Payload.SignalDecoderProfiles) != 2 || current.Payload.Signals[0].Definition.ID != "s1" || current.Payload.Signals[0].Definition.Endpoint.AspectCodes["S"] != 20 {
		t.Fatal(current)
	}
	last = current.Sequence
	if err := f.administrator.DeleteSignal(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	awaitConfigurationEvent(t, reconnected, &last, "signals", "s1", "deleted")
	if err := f.administrator.DeleteSignalProfile(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	awaitConfigurationEvent(t, reconnected, &last, "signal-profiles", p.ID, "deleted")
	if err := f.administrator.DeleteSignalDecoderProfile(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	awaitConfigurationEvent(t, reconnected, &last, "signal-decoder-profiles", d.ID, "deleted")
	final := requestSignalSnapshot(t, reconnected)
	if final.Payload.Signals == nil || len(final.Payload.Signals) != 0 || len(final.Payload.SignalDecoderProfiles) != 1 {
		t.Fatal(final)
	}
}

func TestSignalSnapshotsKeepConfigurationCoherentDuringCRUD(t *testing.T) {
	f, _ := newSignalHTTPFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	base, err := f.db.ExportLayout(ctx)
	if err != nil {
		t.Fatal(err)
	}
	d := model.ATtiny85TargetAProfile()
	if _, err := f.administrator.CreateSignalDecoderProfile(ctx, d); err != nil {
		t.Fatal(err)
	}
	v := base.Signals[0]
	v.Endpoint.DecoderProfileID = d.ID
	v.Endpoint.AspectBindings = map[model.SignalAspectID]string{"S": "STOP", "A": "WARNING", "VL": "CLEAR"}
	v.Endpoint.AspectCodes = nil
	if _, err := f.administrator.UpdateSignal(ctx, v); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		close(started)
		previous := v.ProfileID
		for i := 0; i < 8; i++ {
			p := model.SNCFBAL3Profile()
			p.ID = fmt.Sprintf("PROFILE_%d", i)
			if _, err := f.administrator.CreateSignalProfile(ctx, p); err != nil {
				done <- err
				return
			}
			v.ProfileID = p.ID
			if _, err := f.administrator.UpdateSignal(ctx, v); err != nil {
				done <- err
				return
			}
			if err := f.administrator.DeleteSignalProfile(ctx, previous); err != nil {
				done <- err
				return
			}
			previous = p.ID
		}
		done <- nil
	}()
	<-started
	for i := 0; i < 30; i++ {
		payload, err := f.api.snapshotConfiguration(ctx)
		if err != nil {
			t.Fatal(err)
		}
		l := base
		l.SignalProfiles = payload.SignalProfiles
		l.SignalDecoderProfiles = payload.SignalDecoderProfiles
		l.Signals = []model.SignalDefinition{}
		for _, signal := range payload.Signals {
			l.Signals = append(l.Signals, signal.Definition)
		}
		definition, err := topology.DefinitionFromLayout(l)
		if err != nil || definition.SignallingRevision != payload.SignallingRevision {
			t.Fatal("snapshot mixed configuration generations", payload, err)
		}
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}
