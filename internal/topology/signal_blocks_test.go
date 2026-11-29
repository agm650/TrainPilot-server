package topology

import (
	"reflect"
	"testing"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/model/topologyfixture"
)

func TestSignalBlockOffsetsFollowOrientationAndDoNotSkipUncoveredTrack(t *testing.T) {
	l := model.LayoutDefinition{TopologyNodes: []model.TopologyNode{{ID: "a", Kind: model.TopologyNodeBoundary}, {ID: "b", Kind: model.TopologyNodeJoint}, {ID: "c", Kind: model.TopologyNodeJoint}, {ID: "d", Kind: model.TopologyNodeBoundary}}, TrackSections: []model.TrackSection{{ID: "ab", Name: "AB", NodeAID: "a", NodeBID: "b"}, {ID: "bc", Name: "BC", NodeAID: "b", NodeBID: "c"}, {ID: "cd", Name: "CD", NodeAID: "c", NodeBID: "d"}}, Blocks: []model.BlockDefinition{{ID: "one", Name: "One", TrackSectionIDs: []string{"ab"}}, {ID: "two", Name: "Two", TrackSectionIDs: []string{"bc"}}, {ID: "three", Name: "Three", TrackSectionIDs: []string{"cd"}}}}
	g, err := Build(l)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		section, entry string
		want           []string
	}{{"ab", "a", []string{"one", "two", "three"}}, {"cd", "d", []string{"three", "two", "one"}}} {
		path := g.TraceSignalBlocks(model.SignalPlacement{TrackSectionID: tc.section, EntryNodeID: tc.entry}, nil, "", 17)
		if !path.Complete || !reflect.DeepEqual(path.BlockIDs, tc.want) {
			t.Fatal(path)
		}
	}
	l.Blocks = append(l.Blocks[:1], l.Blocks[2:]...)
	g, err = Build(l)
	if err != nil {
		t.Fatal(err)
	}
	path := g.TraceSignalBlocks(model.SignalPlacement{TrackSectionID: "ab", EntryNodeID: "a"}, nil, "", 17)
	if path.Complete || !reflect.DeepEqual(path.BlockIDs, []string{"one"}) {
		t.Fatal("uncovered track was skipped", path)
	}
}

func TestSignalBlockOffsetsRequireSelectedTurnoutBranch(t *testing.T) {
	l := topologyfixture.Simple()
	id := l.Turnouts[0].ID
	l.Blocks = []model.BlockDefinition{{ID: "points", Name: "Points", TurnoutIDs: []string{id}}}
	for _, port := range l.TurnoutTopologies[0].Ports {
		outer := "outer-" + port.ID
		l.TopologyNodes = append(l.TopologyNodes, model.TopologyNode{ID: outer, Kind: model.TopologyNodeBoundary})
		l.TrackSections = append(l.TrackSections, model.TrackSection{ID: port.ID, Name: port.ID, NodeAID: outer, NodeBID: port.NodeID})
		l.Blocks = append(l.Blocks, model.BlockDefinition{ID: port.ID, Name: port.ID, TrackSectionIDs: []string{port.ID}})
	}
	g, err := Build(l)
	if err != nil {
		t.Fatal(err)
	}
	placement := model.SignalPlacement{TrackSectionID: "stem", EntryNodeID: "outer-stem"}
	for _, tc := range []struct {
		position string
		want     []string
		complete bool
	}{
		{"", []string{"stem"}, false},
		{"straight", []string{"stem", "points", "straight"}, true},
		{"diverging", []string{"stem", "points", "diverging"}, true},
	} {
		path := g.TraceSignalBlocks(placement, map[string]string{id: tc.position}, "", 17)
		if path.Complete != tc.complete || !reflect.DeepEqual(path.BlockIDs, tc.want) {
			t.Fatal(tc.position, path)
		}
	}
}
