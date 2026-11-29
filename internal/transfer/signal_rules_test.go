package transfer

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/model"
)

func TestDeclarativeOwnedSignalArchiveRoundTripAndVersionGuards(t *testing.T) {
	l := signallingLayout()
	zero := 0
	p := model.SignalProfile{ID: model.SignalInstanceProfileID("s1"), OwnerSignalID: "s1", SourceProfileID: "removed-template", Name: "Instance", RuleSetID: model.SignalRuleSetDeclarative, FallbackAspect: "stop", Aspects: []model.SignalAspect{{ID: "stop", Name: "Stop", Role: model.SignalRoleStop}, {ID: "go", Name: "Go", Role: model.SignalRoleProceed}}, SelectionRules: &model.SignalSelectionRules{SchemaVersion: 1, FallbackAspectID: "stop", Rules: []model.SignalSelectionRule{{ID: "free", AspectID: "go", When: model.SignalCondition{Type: "block.occupancy", Target: &model.SignalConditionTarget{Offset: &zero}, Equals: "free"}}}}, ClientPresentation: &model.SignalClientPresentation{Schema: "example/v1", Data: json.RawMessage(`{"renderer":"client"}`)}}
	l.SignalProfiles = []model.SignalProfile{p}
	l.Signals[0].ProfileID = p.ID
	l.Signals[0].FallbackAspect = "stop"
	l.Signals[0].Downstream.Aspect = "stop"
	l.Signals[0].Endpoint.AspectCodes = map[model.SignalAspectID]int{"stop": 0, "go": 16}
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
	loaded := doc.Layout.SignalProfiles[0]
	if loaded.OwnerSignalID != "s1" || loaded.SourceProfileID != "removed-template" || loaded.SelectionRules.Rules[0].ID != "free" || loaded.ClientPresentation == nil {
		t.Fatal("archive lost instance configuration", loaded)
	}
	old, err := writeArchive(Manifest{Format: FormatID, Version: 14, PackageType: "layout", CreatedAt: time.Now()}, "layout.json", LayoutDocument{Layout: l})
	if err != nil {
		t.Fatal(err)
	}
	if readArchive(old, "layout", "layout.json", &LayoutDocument{}) == nil {
		t.Fatal("new rules accepted under old manifest")
	}
	l.Signals[0].ProfileConfiguration = &p
	if _, err := BuildLayoutArchive(time.Now(), l); err == nil {
		t.Fatal("write-only inline configuration exported")
	}
}
