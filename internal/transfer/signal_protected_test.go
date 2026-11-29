package transfer

import (
	"context"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/model"
)

func TestProtectedBALArchivePreservesDistinctStopsAndMapping(t *testing.T) {
	l := signallingLayout()
	p := model.SNCFBAL4Profile()
	l.SignalProfiles = []model.SignalProfile{p}
	l.Routes = []model.RouteDefinition{{ID: "protect", Name: "Protected", EntryNodeID: "a", ExitNodeID: "b", BlockIDs: []string{"block"}}}
	d := &l.Signals[0]
	d.ProfileID, d.Mode, d.FallbackAspect = p.ID, model.SignalModeAutomatic, "C"
	d.Downstream = model.SignalDownstream{}
	d.Routes = []model.SignalRouteBinding{{RouteID: "protect", Downstream: model.SignalDownstream{Kind: model.SignalDownstreamTerminal, Aspect: "C"}}}
	d.Endpoint.AspectCodes = map[model.SignalAspectID]int{"C": 31, "S": 7, "A": 13, "VL": 27}
	data, err := BuildLayoutArchive(time.Now(), l)
	if err != nil {
		t.Fatal(err)
	}
	svc := New(openArchiveStore(t), events.New(), clock.Real{})
	if err := svc.ImportLayout(context.Background(), model.User{Role: model.RoleAdministrator}, data, true); err != nil {
		t.Fatal(err)
	}
	out, err := svc.ExportLayout(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var doc LayoutDocument
	if err := readArchive(out, "layout", "layout.json", &doc); err != nil {
		t.Fatal(err)
	}
	profile, signal := doc.Layout.SignalProfiles[0], doc.Layout.Signals[0]
	if profile.OccupiedBlockAspect() != "S" || signal.FallbackAspect != "C" || signal.Endpoint.AspectCodes["C"] != 31 || signal.Endpoint.AspectCodes["S"] != 7 {
		t.Fatal(profile, signal)
	}
}
