package api

import (
	"context"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
)

func TestDirectionAPISharedMastAndReferences(t *testing.T) {
	f, runtime := newSignalHTTPFixture(t)
	ctx := context.Background()
	l, err := f.db.ExportLayout(ctx)
	if err != nil {
		t.Fatal(err)
	}
	main := l.Signals[0]
	l.Routes = []model.RouteDefinition{{ID: "direction", Name: "Direction", EntryNodeID: main.Placement.EntryNodeID, ExitNodeID: "b", BlockIDs: []string{main.ProtectedBlockID}}}
	// The fixture's section endpoint is resolved explicitly, independent of IDs.
	for _, section := range l.TrackSections {
		if section.ID == main.Placement.TrackSectionID {
			l.Routes[0].ExitNodeID = section.NodeBID
			if section.NodeBID == main.Placement.EntryNodeID {
				l.Routes[0].ExitNodeID = section.NodeAID
			}
		}
	}
	p := model.SNCFTID3Profile()
	l.SignalProfiles = append(l.SignalProfiles, p)
	if err := runtime.ApplyLayout(ctx, func() error { return f.db.ImportLayout(ctx, l, true) }); err != nil {
		t.Fatal(err)
	}
	d := main
	d.ID, d.Name, d.ProfileID, d.MainSignalID, d.Mode, d.FallbackAspect = "tid", "TID", p.ID, main.ID, model.SignalModeAutomatic, "OFF"
	d.Downstream = model.SignalDownstream{}
	d.Routes = []model.SignalRouteBinding{{RouteID: "direction", Indication: "D2", Downstream: model.SignalDownstream{Kind: model.SignalDownstreamTerminal, Aspect: "OFF"}}}
	d.Endpoint = model.SignalEndpoint{Kind: model.SignalEndpointDCCExtended, LinearAddress: 20, AspectCodes: map[model.SignalAspectID]int{"OFF": 0, "D1": 8, "D2": 17, "D3": 27}}
	created, err := f.administrator.CreateSignal(ctx, d)
	if err != nil || created.MainSignalID != main.ID || created.Routes[0].Indication != "D2" {
		t.Fatal(created, err)
	}
	bad := d
	bad.Routes = append([]model.SignalRouteBinding{}, d.Routes...)
	bad.Routes[0].Indication = "OFF"
	_, err = f.administrator.UpdateSignal(ctx, bad)
	requireSignalHTTPError(t, err, 400)
	requireSignalHTTPError(t, f.administrator.DeleteSignal(ctx, main.ID), 409)
	// A failed configuration write resets observations but retains both targets.
	if err := f.db.ReserveRoute(ctx, "direction", "owner"); err != nil {
		t.Fatal(err)
	}
	if err := f.db.ActivateRoute(ctx, "direction", "owner"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		value, err := f.viewer.Signal(ctx, "tid")
		if err != nil {
			t.Fatal(err)
		}
		if !value.State.Pending && value.State.CommandedAspect != nil && *value.State.CommandedAspect == "D2" {
			if value.State.ReportQuality != nil && *value.State.ReportQuality == "physical" {
				t.Fatal("invented physical confirmation")
			}
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("TID direction did not reach the existing read API")
}
