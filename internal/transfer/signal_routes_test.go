package transfer

import (
	"context"
	"github.com/agm650/TrainPilot-server/internal/model"
	"testing"
	"time"
)

func TestSignalRouteArchiveVersionAndRoundTrip(t *testing.T) {
	l := signallingLayout()
	d := &l.Signals[0]
	d.Routes = []model.SignalRouteBinding{{RouteID: "r", Downstream: d.Downstream}}
	d.Downstream = model.SignalDownstream{}
	l.Routes = []model.RouteDefinition{{ID: "r", Name: "Route", EntryNodeID: "a", ExitNodeID: "b", BlockIDs: []string{"block"}, TurnoutStates: map[string]string{}}}
	data, err := BuildLayoutArchive(time.Now(), l)
	if err != nil {
		t.Fatal(err)
	}
	var doc LayoutDocument
	if err := readArchive(data, "layout", "layout.json", &doc); err != nil {
		t.Fatal(err)
	}
	db := openArchiveStore(t)
	if err := db.ImportLayout(context.Background(), doc.Layout, true); err != nil {
		t.Fatal(err)
	}
	got, err := db.ExportLayout(context.Background())
	if err != nil || len(got.Signals[0].Routes) != 1 {
		t.Fatal(got, err)
	}
	legacy, err := writeArchive(Manifest{Format: FormatID, Version: 10, PackageType: "layout", CreatedAt: time.Now()}, "layout.json", LayoutDocument{Layout: l})
	if err != nil {
		t.Fatal(err)
	}
	if readArchive(legacy, "layout", "layout.json", &doc) == nil {
		t.Fatal("route bindings accepted in old manifest")
	}
}
