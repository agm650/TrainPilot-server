package model

import "testing"

func TestSignalRouteDependencies(t *testing.T) {
	l := signalLineLayout()
	l.Routes = []RouteDefinition{{ID: "r1", EntryNodeID: "a", ExitNodeID: "c", BlockIDs: []string{"block-a", "block-b"}}, {ID: "r2", EntryNodeID: "a", ExitNodeID: "b", BlockIDs: []string{"block-a"}}}
	l.Signals[0].Routes = []SignalRouteBinding{{RouteID: "r1", Downstream: l.Signals[0].Downstream}, {RouteID: "r2", Downstream: SignalDownstream{Kind: SignalDownstreamTerminal, Aspect: "HALT"}}}
	l.Signals[0].Downstream = SignalDownstream{}
	if err := ValidateSignalDefinitions(l); err != nil {
		t.Fatal(err)
	}
	d, err := ResolveSignalDependency(l, "a", "r1")
	if err != nil || d.ProtectedBlockID != "block-a" || d.NextBlockID != "block-b" || d.ExitNodeID != "b" {
		t.Fatalf("%+v %v", d, err)
	}
	d, err = ResolveSignalDependency(l, "a", "r2")
	if err != nil || d.NextBlockID != "" {
		t.Fatalf("%+v %v", d, err)
	}
	for name, mutate := range map[string]func(*LayoutDefinition){
		"missing route":              func(l *LayoutDefinition) { l.Routes = nil },
		"duplicate binding":          func(l *LayoutDefinition) { l.Signals[0].Routes[1].RouteID = "r1" },
		"reversed route":             func(l *LayoutDefinition) { l.Routes[0].EntryNodeID = "c" },
		"missing block":              func(l *LayoutDefinition) { l.Routes[0].BlockIDs = nil },
		"missing downstream":         func(l *LayoutDefinition) { l.Signals = l.Signals[:1] },
		"ambiguous fixed and routed": func(l *LayoutDefinition) { l.Signals[0].Downstream = l.Signals[0].Routes[0].Downstream },
	} {
		t.Run(name, func(t *testing.T) {
			copy := l
			copy.Signals = append([]SignalDefinition(nil), l.Signals...)
			copy.Signals[0].Routes = append([]SignalRouteBinding(nil), l.Signals[0].Routes...)
			copy.Routes = append([]RouteDefinition(nil), l.Routes...)
			mutate(&copy)
			if ValidateSignalDefinitions(copy) == nil {
				t.Fatal("invalid dependency accepted")
			}
		})
	}
}

func TestSignalDependencyDirectionAndUndetectedBlock(t *testing.T) {
	l := signalLineLayout() // No detector is required to configure dependencies.
	d, err := ResolveSignalDependency(l, "a", "")
	if err != nil || d.NextBlockID != "block-b" {
		t.Fatalf("%+v %v", d, err)
	}
	l.Signals[0].Placement.EntryNodeID = "b"
	l.Signals[0].Downstream = SignalDownstream{Kind: SignalDownstreamTerminal, Aspect: "HALT"}
	d, err = ResolveSignalDependency(l, "a", "")
	if err != nil || d.ExitNodeID != "a" {
		t.Fatalf("%+v %v", d, err)
	}
}

func TestSignalRouteCannotAuthorizeUsingAnExtraProtectionBlockBehindSignal(t *testing.T) {
	l := signalLineLayout()
	l.TopologyNodes[0].Kind = TopologyNodeJoint
	l.TopologyNodes = append(l.TopologyNodes, TopologyNode{ID: "behind", Kind: TopologyNodeBoundary})
	l.TrackSections = append(l.TrackSections, TrackSection{ID: "behind-a", Name: "Behind", NodeAID: "behind", NodeBID: "a"})
	l.Blocks = append(l.Blocks, BlockDefinition{ID: "behind", Name: "Behind", TrackSectionIDs: []string{"behind-a"}})
	l.Routes = []RouteDefinition{{ID: "reverse", Name: "Reverse", EntryNodeID: "a", ExitNodeID: "behind", BlockIDs: []string{"behind", "block-a"}}}
	l.Signals[0].Routes = []SignalRouteBinding{{RouteID: "reverse", Downstream: l.Signals[0].Downstream}}
	l.Signals[0].Downstream = SignalDownstream{}
	if ValidateSignalDefinitions(l) == nil {
		t.Fatal("route ending behind signal authorized an extra protected block")
	}
}
