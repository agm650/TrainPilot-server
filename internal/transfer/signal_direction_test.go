package transfer

import (
	"context"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/model"
)

func TestDirectionArchiveSharedMastAndLegacyGuard(t *testing.T) {
	l := signallingLayout()
	main := l.Signals[0]
	p := model.SNCFTID3Profile()
	l.SignalProfiles = append(l.SignalProfiles, p)
	l.Routes = []model.RouteDefinition{{ID: "direction", Name: "Direction", EntryNodeID: "a", ExitNodeID: "b", BlockIDs: []string{"block"}}}
	d := main
	d.ID, d.ProfileID, d.MainSignalID, d.Mode, d.FallbackAspect = "tid", p.ID, main.ID, model.SignalModeAutomatic, "OFF"
	d.Downstream = model.SignalDownstream{}
	d.Routes = []model.SignalRouteBinding{{RouteID: "direction", Indication: "D3", Downstream: model.SignalDownstream{Kind: model.SignalDownstreamTerminal, Aspect: "OFF"}}}
	d.Endpoint = model.SignalEndpoint{Kind: model.SignalEndpointDCCExtended, LinearAddress: 20, AspectCodes: map[model.SignalAspectID]int{"OFF": 0, "D1": 8, "D2": 17, "D3": 27}}
	l.Signals = append(l.Signals, d)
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
	for _, signal := range doc.Layout.Signals {
		if signal.ID == "tid" && (signal.MainSignalID != main.ID || signal.Routes[0].Indication != "D3") {
			t.Fatal("association or direction lost", signal)
		}
	}
	for _, kind := range []string{"main", "direction"} {
		old := l
		old.Signals = append([]model.SignalDefinition{}, l.Signals...)
		if kind == "main" {
			old.Signals[1].Routes = nil
		} else {
			old.Signals[1].MainSignalID = ""
		}
		archive, err := writeArchive(Manifest{Format: FormatID, Version: 13, PackageType: "layout", CreatedAt: time.Now()}, "layout.json", LayoutDocument{Layout: old})
		if err != nil {
			t.Fatal(err)
		}
		if readArchive(archive, "layout", "layout.json", &LayoutDocument{}) == nil {
			t.Fatal("direction fields accepted under old manifest", kind)
		}
	}
}
