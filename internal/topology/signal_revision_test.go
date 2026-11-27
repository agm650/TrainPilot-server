package topology

import (
	"testing"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/model/topologyfixture"
)

func TestSignalMetadataPreservesLegacyPhysicalRevision(t *testing.T) {
	layout := topologyfixture.PassingStation()
	before, err := DefinitionFromLayout(layout)
	if err != nil {
		t.Fatal(err)
	}
	layout.SignalProfiles = []model.SignalProfile{model.SNCFBAL3Profile()}
	after, err := DefinitionFromLayout(layout)
	if err != nil {
		t.Fatal(err)
	}
	if before.Revision != after.Revision {
		t.Fatal("optional signal metadata changed the checksum recomputed by legacy graph clients")
	}
	if before.SignallingRevision != "" || after.SignallingRevision == "" {
		t.Fatal("missing independent signalling revision")
	}
	after.SignalProfiles[0].Name = "Changed"
	if _, err := BuildDefinition(after, layout.Turnouts); err == nil {
		t.Fatal("modified signalling metadata passed revision validation")
	}
}

func TestDecoderMetadataRevisionAndOwnedMappings(t *testing.T) {
	l := topologyfixture.PassingStation()
	l.SignalDecoderProfiles = []model.SignalDecoderProfile{model.ATtiny85TargetAProfile()}
	a, err := DefinitionFromLayout(l)
	if err != nil {
		t.Fatal(err)
	}
	l.SignalDecoderProfiles[0].AspectCodes["STOP"] = 9
	if a.SignalDecoderProfiles[0].AspectCodes["STOP"] != 0 {
		t.Fatal("canonical definition shares caller mapping")
	}
	b, err := DefinitionFromLayout(l)
	if err != nil || a.Revision != b.Revision || a.SignallingRevision == b.SignallingRevision {
		t.Fatal(a, b, err)
	}
}

func TestSignalRouteRevisionOwnsCanonicalDefinitions(t *testing.T) {
	p := model.SNCFBAL3Profile()
	l := model.LayoutDefinition{SignalProfiles: []model.SignalProfile{p}, TopologyNodes: []model.TopologyNode{{ID: "a", Kind: model.TopologyNodeBoundary}, {ID: "b", Kind: model.TopologyNodeJoint}, {ID: "c", Kind: model.TopologyNodeBoundary}}, TrackSections: []model.TrackSection{{ID: "ab", Name: "AB", NodeAID: "a", NodeBID: "b"}, {ID: "bc", Name: "BC", NodeAID: "b", NodeBID: "c"}}, Blocks: []model.BlockDefinition{{ID: "a", Name: "A", TrackSectionIDs: []string{"ab"}}, {ID: "b", Name: "B", TrackSectionIDs: []string{"bc"}}}}
	l.Routes = []model.RouteDefinition{{ID: "main", Name: "Main", EntryNodeID: "a", ExitNodeID: "c", BlockIDs: []string{"b", "a"}, TurnoutStates: map[string]string{}}, {ID: "terminal", Name: "Terminal", EntryNodeID: "a", ExitNodeID: "b", BlockIDs: []string{"a"}, TurnoutStates: map[string]string{}}}
	terminal := model.SignalDownstream{Kind: model.SignalDownstreamTerminal, Aspect: "S"}
	l.Signals = []model.SignalDefinition{{ID: "s", Name: "S", ProfileID: p.ID, Placement: model.SignalPlacement{TrackSectionID: "ab", EntryNodeID: "a"}, ProtectedBlockID: "a", Routes: []model.SignalRouteBinding{{RouteID: "main", Downstream: terminal}, {RouteID: "terminal", Downstream: terminal}}, Endpoint: model.SignalEndpoint{Kind: model.SignalEndpointDCCExtended, LinearAddress: 1, AspectCodes: map[model.SignalAspectID]int{"S": 0, "A": 7, "VL": 16}}}}
	before, err := DefinitionFromLayout(l)
	if err != nil {
		t.Fatal(err)
	}
	l.Routes[0], l.Routes[1] = l.Routes[1], l.Routes[0]
	l.Signals[0].Routes[0], l.Signals[0].Routes[1] = l.Signals[0].Routes[1], l.Signals[0].Routes[0]
	after, err := DefinitionFromLayout(l)
	if err != nil || before.SignallingRevision != after.SignallingRevision {
		t.Fatal("input order changed revision", err)
	}
	for i := range l.Routes {
		l.Routes[i].TurnoutStates = nil
	}
	normalized, err := DefinitionFromLayout(l)
	if err != nil || before.SignallingRevision != normalized.SignallingRevision {
		t.Fatal("nil route requirements changed canonical revision", err)
	}
	for _, r := range normalized.RouteDefinitions {
		if r.TurnoutStates == nil {
			t.Fatal("public route requirements must be an object")
		}
	}
	before.RouteDefinitions[0].TurnoutStates["changed"] = "straight"
	for _, r := range l.Routes {
		if len(r.TurnoutStates) != 0 {
			t.Fatal("returned definition aliases caller route")
		}
	}
	if _, err := BuildDefinition(before, nil); err == nil {
		t.Fatal("modified route metadata retained valid revision")
	}
}
