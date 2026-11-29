package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station/simulator"
	"github.com/agm650/TrainPilot-server/internal/transfer"
)

func TestSignalAnchorDrawingAPIKeepsRunningSignalAndPublishesChanges(t *testing.T) {
	f, runtime := newSignalHTTPFixture(t)
	ctx := context.Background()
	c := f.administrator
	if err := f.occupancy.Observe(ctx, model.OccupancyObservation{ProviderID: "external", SensorID: "one", State: model.OccupancyFree, Sequence: 1, ObservedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := f.dispatcher.SetSignalAspect(ctx, "s1", "VL"); err != nil {
		t.Fatal(err)
	}
	commands, revision := len(f.simulator.ExtendedAccessoryCommands()), f.occupancy.Snapshot().Revision
	before, etag, err := f.viewer.LayoutPresentationWithETag(ctx)
	if err != nil || etag == "" || before.TopologyRevision == "" || before.SignallingRevision == "" {
		t.Fatal(before, etag, err)
	}
	p := model.EmptyLayoutPresentation()
	p.Nodes = []model.LayoutNodePosition{{NodeID: "a"}, {NodeID: "b", X: 200}}
	p.TrackSections = []model.LayoutTrackPath{{TrackSectionID: "ab", Segments: []model.LayoutTrackSegment{{Type: "line", To: &model.LayoutPoint{X: 200}}}}}
	p.Signals = []model.LayoutSignalPosition{{SignalID: "s1", X: 999, Anchor: &model.LayoutSignalAnchor{Kind: "track-section", TrackSectionID: "ab", PositionRatio: .35, LateralOffset: 12}}}
	events, _, unsubscribe := f.bus.SubscribeTypesWithOverflow(8, "layout.presentation.changed")
	defer unsubscribe()
	ws := dialTestWebSocket(t, f.server.URL, f.viewer.AccessToken)
	defer ws.close()
	snapshot := readTestSnapshot(t, ws)
	d, next, err := c.UpdateLayoutPresentation(ctx, p, etag)
	if err != nil || d.Signals[0].X != 70 || d.Signals[0].Y != 12 || next == etag || d.TopologyRevision != before.TopologyRevision || d.SignallingRevision != before.SignallingRevision {
		t.Fatal(d, next, err)
	}
	select {
	case e := <-events:
		if e.Type != "layout.presentation.changed" {
			t.Fatal(e)
		}
	case <-time.After(time.Second):
		t.Fatal("drawing event missing")
	}
	for {
		var e signalWireFrame
		ws.readJSON(t, &e)
		if e.Sequence <= snapshot.Sequence {
			t.Fatal("out of order drawing event", e)
		}
		if e.Type == "layout.presentation.changed" {
			var payload struct {
				Revision string `json:"revision"`
			}
			if err := json.Unmarshal(e.Payload, &payload); err != nil || payload.Revision != d.Revision {
				t.Fatal(payload, err)
			}
			break
		}
	}
	resync := requestSignalSnapshot(t, ws)
	if resync.Payload.LayoutPresentationRevision != d.Revision || resync.Payload.TopologyRevision != d.TopologyRevision {
		t.Fatal("drawing snapshot incoherent", resync)
	}
	state, _ := runtime.State("s1")
	if state.DesiredAspect != "VL" || state.CommandedAspect == nil || *state.CommandedAspect != "VL" || len(f.simulator.ExtendedAccessoryCommands()) != commands || f.occupancy.Snapshot().Revision != revision {
		t.Fatal("drawing reset operational state", state)
	}
	idempotent, same, err := c.UpdateLayoutPresentation(ctx, d.LayoutPresentation, next)
	if err != nil || same != next || idempotent.Revision != d.Revision {
		t.Fatal(idempotent, same, err)
	}
	select {
	case e := <-events:
		t.Fatal("identical drawing emitted event", e)
	default:
	}
	_, _, err = c.UpdateLayoutPresentation(ctx, p, etag)
	requireClientProblem(t, err, 412, "layout_presentation_revision_conflict")
	signal, err := c.Signal(ctx, "s1")
	if err != nil {
		t.Fatal(err)
	}
	signal.Definition.Placement.EntryNodeID = "b"
	if _, err := c.UpdateSignal(ctx, signal.Definition); err != nil {
		t.Fatal(err)
	}
	reversed, current, err := c.LayoutPresentationWithETag(ctx)
	if err != nil || reversed.Signals[0].RotationDegrees != 180 || reversed.Signals[0].Y != 12 {
		t.Fatal(reversed, err)
	}
	select {
	case <-events:
	case <-time.After(time.Second):
		t.Fatal("logical rotation did not invalidate drawing")
	}
	_, _, err = c.UpdateLayoutPresentation(ctx, p, next)
	requireClientProblem(t, err, 412, "layout_presentation_revision_conflict")
	free := reversed.LayoutPresentation
	free.Signals[0].Anchor = nil
	free.Signals[0].X = 20
	free.TrackSections = nil
	detached, _, err := c.UpdateLayoutPresentation(ctx, free, current)
	if err != nil || detached.Signals[0].Anchor != nil || detached.Signals[0].X != 20 {
		t.Fatal(detached, err)
	}
}

func signalAnchorRawArchive(t *testing.T, l model.LayoutDefinition) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, entry := range []struct {
		name  string
		value any
	}{{"manifest.json", transfer.Manifest{Format: transfer.FormatID, Version: transfer.LayoutFormatVersion, PackageType: "layout", CreatedAt: time.Now()}}, {"layout.json", transfer.LayoutDocument{Layout: l}}} {
		file, err := w.Create(entry.name)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.NewEncoder(file).Encode(entry.value); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestSignalAnchorSectionDeletionRetiresEndpointAndRollsBackFailedStop(t *testing.T) {
	f, runtime := newSignalHTTPFixture(t)
	ctx := context.Background()
	if err := f.occupancy.Observe(ctx, model.OccupancyObservation{ProviderID: "external", SensorID: "one", State: model.OccupancyFree, Sequence: 1, ObservedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := f.dispatcher.SetSignalAspect(ctx, "s1", "VL"); err != nil {
		t.Fatal(err)
	}
	l, err := f.db.ExportLayout(ctx)
	if err != nil {
		t.Fatal(err)
	}
	l.TrackSections = nil
	l.TopologyNodes = nil
	l.Blocks = nil
	l.Routes = nil
	l.FeedbackMappings = nil
	l.OccupancySensorMappings = nil
	l.Presentation = nil
	archive := signalAnchorRawArchive(t, l)
	commands := len(f.simulator.ExtendedAccessoryCommands())
	status, result := postLayoutValidation(t, f.server.URL, f.administrator.AccessToken, archive)
	if status != 200 || !result.Valid || len(result.Effects.DeletedSignalIDs) != 1 || result.Effects.DeletedSignalIDs[0] != "s1" || len(f.simulator.ExtendedAccessoryCommands()) != commands {
		t.Fatal(status, result)
	}
	state, _ := runtime.State("s1")
	if state.DesiredAspect != "VL" {
		t.Fatal("preflight changed runtime", state)
	}
	if err := f.simulator.SetOperationFault(simulator.OpExtendedAccessory, simulator.OperationFault{Error: errors.New("retirement failed"), Remaining: 1}); err != nil {
		t.Fatal(err)
	}
	err = f.administrator.ImportLayout(ctx, archive, true)
	requireClientProblem(t, err, 503, "signal_unavailable")
	if _, err := f.db.Signal(ctx, "s1"); err != nil {
		t.Fatal("failed old stop removed configuration", err)
	}
	waitForAPISignal(t, runtime, func(v model.SignalState) bool {
		return !v.Pending && v.CommandedAspect != nil && *v.CommandedAspect == "S"
	})
	start := len(f.simulator.ExtendedAccessoryCommands())
	changes, _, unsub := f.bus.SubscribeTypesWithOverflow(8, "layout.imported", "layout.presentation.changed")
	defer unsub()
	if err := f.administrator.ImportLayout(ctx, archive, true); err != nil {
		t.Fatal(err)
	}
	if len(runtime.Signals()) != 0 {
		t.Fatal("deleted signal still in runtime")
	}
	records := f.simulator.ExtendedAccessoryCommands()[start:]
	if len(records) == 0 || records[0].Command.Address != 1 || records[0].Command.Aspect != 0 {
		t.Fatal("old endpoint was not retired", records)
	}
	select {
	case e := <-changes:
		if e.Type != "layout.imported" {
			t.Fatal(e)
		}
	default:
		t.Fatal("layout import event missing")
	}
	select {
	case e := <-changes:
		t.Fatal("import emitted duplicate drawing event", e)
	default:
	}
}

func TestSignalAnchorDrawingAPIRejectsMissingPreconditionsAndMalformedInput(t *testing.T) {
	f, _ := newSignalHTTPFixture(t)
	ctx := context.Background()
	_, etag, err := f.viewer.LayoutPresentationWithETag(ctx)
	if err != nil {
		t.Fatal(err)
	}
	valid := `{"coordinateSystem":"layout-units","gridSpacing":20,"nodes":[],"trackSections":[],"turnouts":[],"blocks":[],"signals":[]}`
	for _, tc := range []struct {
		name, token, etag, body string
		status                  int
		code                    string
	}{
		{"anonymous", "", etag, valid, 401, "missing_token"},
		{"viewer", f.viewer.AccessToken, "", "invalid", 403, "permission_denied"},
		{"missing-etag", f.administrator.AccessToken, "", valid, 428, "layout_presentation_precondition_required"},
		{"weak", f.administrator.AccessToken, "W/" + etag, valid, 400, "layout_presentation_precondition_invalid"},
		{"star", f.administrator.AccessToken, "*", valid, 400, "layout_presentation_precondition_invalid"},
		{"multiple", f.administrator.AccessToken, etag + ", " + etag, valid, 400, "layout_presentation_precondition_invalid"},
		{"missing-array", f.administrator.AccessToken, etag, strings.Replace(valid, `,"signals":[]`, "", 1), 400, "layout_presentation_invalid"},
		{"null-array", f.administrator.AccessToken, etag, strings.Replace(valid, `"signals":[]`, `"signals":null`, 1), 400, "layout_presentation_invalid"},
		{"omitted-anchor", f.administrator.AccessToken, etag, strings.Replace(valid, `"signals":[]`, `"signals":[{"signalId":"s1","x":0,"y":0,"rotationDegrees":0,"mirrored":false}]`, 1), 400, "layout_signal_anchor_invalid"},
		{"incomplete-anchor", f.administrator.AccessToken, etag, strings.Replace(valid, `"signals":[]`, `"signals":[{"signalId":"s1","anchor":{"kind":"track-section","trackSectionId":"ab"}}]`, 1), 400, "invalid_json"},
		{"context-in-body", f.administrator.AccessToken, etag, strings.Replace(valid, `"gridSpacing":20`, `"gridSpacing":20,"revision":"fake"`, 1), 400, "invalid_json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequestWithContext(ctx, http.MethodPut, f.server.URL+"/api/v1/layout/presentation", strings.NewReader(tc.body))
			if err != nil {
				t.Fatal(err)
			}
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			if tc.etag != "" {
				req.Header.Set("If-Match", tc.etag)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			data, _ := io.ReadAll(resp.Body)
			var p problem
			if err := json.Unmarshal(data, &p); err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != tc.status || p.Code != tc.code {
				t.Fatalf("status=%d body=%s", resp.StatusCode, data)
			}
			if (tc.status == 412 || tc.status == 428) && p.Category != "conflict" {
				t.Fatal(p)
			}
		})
	}
	_, after, err := f.viewer.LayoutPresentationWithETag(ctx)
	if err != nil || after != etag {
		t.Fatal("rejected drawing mutated configuration", after, err)
	}
}
