package model_test

import (
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/model/topologyfixture"
	"testing"
)

func TestSignalDependenciesFollowRouteTurnoutDirection(t *testing.T) {
	l := topologyfixture.Simple()
	tid := l.Turnouts[0].ID
	l.TopologyNodes = append(l.TopologyNodes, model.TopologyNode{ID: "entry", Kind: model.TopologyNodeBoundary}, model.TopologyNode{ID: "end-straight", Kind: model.TopologyNodeBoundary}, model.TopologyNode{ID: "end-diverging", Kind: model.TopologyNodeBoundary})
	l.TrackSections = []model.TrackSection{{ID: "approach", Name: "Approach", NodeAID: "entry", NodeBID: tid + "-stem"}, {ID: "straight", Name: "Straight", NodeAID: tid + "-straight", NodeBID: "end-straight"}, {ID: "diverging", Name: "Diverging", NodeAID: tid + "-diverging", NodeBID: "end-diverging"}}
	l.Blocks = []model.BlockDefinition{{ID: "a", Name: "A", TrackSectionIDs: []string{"approach"}, TurnoutIDs: []string{tid}}, {ID: "b", Name: "B", TrackSectionIDs: []string{"straight"}}, {ID: "c", Name: "C", TrackSectionIDs: []string{"diverging"}}}
	p := model.SNCFBAL3Profile()
	l.SignalProfiles = []model.SignalProfile{p}
	for i, v := range []struct{ id, section, node, block string }{{"s0", "approach", "entry", "a"}, {"s1", "straight", tid + "-straight", "b"}, {"s2", "diverging", tid + "-diverging", "c"}} {
		l.Signals = append(l.Signals, model.SignalDefinition{ID: v.id, Name: v.id, ProfileID: p.ID, Placement: model.SignalPlacement{TrackSectionID: v.section, EntryNodeID: v.node}, ProtectedBlockID: v.block, Downstream: model.SignalDownstream{Kind: model.SignalDownstreamTerminal, Aspect: "S"}, Endpoint: model.SignalEndpoint{Kind: model.SignalEndpointDCCExtended, LinearAddress: i + 1, AspectCodes: map[model.SignalAspectID]int{"S": 0, "A": 7, "VL": 16}}})
	}
	l.Signals[0].Downstream = model.SignalDownstream{}
	for i, position := range []string{"straight", "diverging"} {
		rid := "r-" + position
		next := l.Signals[i+1]
		l.Routes = append(l.Routes, model.RouteDefinition{ID: rid, Name: rid, EntryNodeID: "entry", ExitNodeID: "end-" + position, BlockIDs: []string{"a", next.ProtectedBlockID}, TurnoutStates: map[string]string{tid: position}})
		l.Signals[0].Routes = append(l.Signals[0].Routes, model.SignalRouteBinding{RouteID: rid, Downstream: model.SignalDownstream{Kind: model.SignalDownstreamSignal, SignalID: next.ID}})
	}
	if err := model.ValidateSignalDefinitions(l); err != nil {
		t.Fatal(err)
	}
	for i, r := range l.Routes {
		d, err := model.ResolveSignalDependency(l, "s0", r.ID)
		if err != nil || d.NextBlockID != l.Signals[i+1].ProtectedBlockID {
			t.Fatalf("%+v %v", d, err)
		}
	}
	l.Routes[0].TurnoutStates[tid] = "diverging"
	if model.ValidateSignalDefinitions(l) == nil {
		t.Fatal("wrong route turnout direction accepted")
	}
}
