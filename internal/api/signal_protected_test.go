package api

import (
	"context"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
)

func TestProtectedBALAPIKeepsCarreAndSemaphoreDistinct(t *testing.T) {
	f, runtime := newSignalHTTPFixture(t)
	ctx := context.Background()
	l, err := f.db.ExportLayout(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p := model.SNCFBAL4Profile()
	l.SignalProfiles = []model.SignalProfile{p}
	d := &l.Signals[0]
	d.ProfileID, d.Mode, d.FallbackAspect = p.ID, model.SignalModeAutomatic, "C"
	d.Routes = []model.SignalRouteBinding{{RouteID: "protect", Downstream: model.SignalDownstream{Kind: model.SignalDownstreamTerminal, Aspect: "C"}}}
	d.Downstream = model.SignalDownstream{}
	d.Endpoint.AspectCodes = map[model.SignalAspectID]int{"C": 0, "S": 1, "A": 7, "VL": 16}
	exit := ""
	for _, section := range l.TrackSections {
		if section.ID == d.Placement.TrackSectionID {
			exit = section.NodeBID
			if exit == d.Placement.EntryNodeID {
				exit = section.NodeAID
			}
		}
	}
	l.Routes = []model.RouteDefinition{{ID: "protect", Name: "Protected", EntryNodeID: d.Placement.EntryNodeID, ExitNodeID: exit, BlockIDs: []string{d.ProtectedBlockID}}}
	if err := runtime.ApplyLayout(ctx, func() error { return f.db.ImportLayout(ctx, l, true) }); err != nil {
		t.Fatal(err)
	}
	wait := func(aspect model.SignalAspectID) {
		t.Helper()
		waitForAPISignal(t, runtime, func(v model.SignalState) bool {
			return !v.Pending && v.CommandedAspect != nil && *v.CommandedAspect == aspect
		})
	}
	wait("C")
	bad := *d
	bad.FallbackAspect = "S"
	_, err = f.administrator.UpdateSignal(ctx, bad)
	requireSignalHTTPError(t, err, 400)
	if err := f.occupancy.Observe(ctx, model.OccupancyObservation{ProviderID: "external", SensorID: "one", State: model.OccupancyFree, Sequence: 1, ObservedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.ReserveRoute(ctx, "protect", "owner"); err != nil {
		t.Fatal(err)
	}
	if err := f.db.ActivateRoute(ctx, "protect", "owner"); err != nil {
		t.Fatal(err)
	}
	wait("A")
	if err := f.occupancy.Observe(ctx, model.OccupancyObservation{ProviderID: "external", SensorID: "one", State: model.OccupancyOccupied, Sequence: 2, ObservedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	wait("S")
	value, err := f.viewer.Signal(ctx, "s1")
	if err != nil || value.State.ComputedAspect != "S" || value.Definition.FallbackAspect != "C" {
		t.Fatal(value, err)
	}
	if err := f.db.ReleaseRoute(ctx, "protect", "owner"); err != nil {
		t.Fatal(err)
	}
	wait("C")
}
