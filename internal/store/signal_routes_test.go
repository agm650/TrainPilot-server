package store

import (
	"context"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/topology"
	"testing"
)

func TestSignalRouteReferencesSurviveImportAndRejectDeletion(t *testing.T) {
	ctx := context.Background()
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	l := signalTestLayout()
	p := model.SNCFBAL3Profile()
	a := testSignalDefinition()
	b := testSignalDefinition()
	b.ID = "s2"
	b.Endpoint.LinearAddress = 2
	b.Placement = model.SignalPlacement{TrackSectionID: "bc", EntryNodeID: "b"}
	b.ProtectedBlockID = "block-b"
	a.Routes = []model.SignalRouteBinding{{RouteID: "r1", Downstream: model.SignalDownstream{Kind: model.SignalDownstreamSignal, SignalID: "s2"}}, {RouteID: "r2", Downstream: a.Downstream}}
	a.Downstream = model.SignalDownstream{}
	l.SignalProfiles = []model.SignalProfile{p}
	l.Signals = []model.SignalDefinition{a, b}
	l.Routes = []model.RouteDefinition{{ID: "r1", Name: "One", EntryNodeID: "a", ExitNodeID: "c", BlockIDs: []string{"block", "block-b"}}, {ID: "r2", Name: "Two", EntryNodeID: "a", ExitNodeID: "b", BlockIDs: []string{"block"}}}
	if err := db.ImportLayout(ctx, l, true); err != nil {
		t.Fatal(err)
	}
	got, err := db.ExportLayout(ctx)
	if err != nil || len(got.Signals[0].Routes) != 2 {
		t.Fatal(got, err)
	}
	definition, err := topology.DefinitionFromLayout(got)
	if err != nil {
		t.Fatal(err)
	}
	if len(definition.RouteDefinitions) != 2 {
		t.Fatal("public route definitions missing")
	}
	if _, err := topology.BuildDefinition(definition, got.Turnouts); err != nil {
		t.Fatal("client cannot validate routed signal", err)
	}
	if err := db.DeleteSignal(ctx, "s2"); err == nil {
		t.Fatal("routed downstream deleted")
	}
	a.Routes[0].RouteID = "missing"
	if err := db.UpdateSignal(ctx, a); err == nil {
		t.Fatal("unknown route accepted")
	}
	retained, _ := db.Signal(ctx, "s1")
	if retained.Routes[0].RouteID != "r1" {
		t.Fatal("failed update mutated binding")
	}
}
