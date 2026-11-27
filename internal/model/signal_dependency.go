package model

// SignalDependency is derived from oriented topology, never persisted as an
// occupancy observation. NextBlockID is empty at an explicit terminal limit.
type SignalDependency struct {
	SignalID, RouteID, ProtectedBlockID, NextBlockID, ExitNodeID string
	Downstream                                                   SignalDownstream
}

// ResolveSignalDependency follows exactly one continuation in the protected
// block. Selected turnout connections come exclusively from the bound route.
// Missing, cyclic or ambiguous continuations fail closed.
func ResolveSignalDependency(layout LayoutDefinition, signalID, routeID string) (SignalDependency, error) {
	invalid := func(message string) (SignalDependency, error) {
		return SignalDependency{}, &SignalLayoutValidationError{SignalID: signalID, Message: message}
	}
	signals := map[string]SignalDefinition{}
	for _, d := range layout.Signals {
		signals[d.ID] = d
	}
	d, found := signals[signalID]
	if !found {
		return invalid("unknown signal")
	}
	downstream := d.Downstream
	var route RouteDefinition
	if len(d.Routes) != 0 {
		bound := false
		for _, binding := range d.Routes {
			if binding.RouteID == routeID {
				downstream, bound = binding.Downstream, true
			}
		}
		if !bound {
			return invalid("route is not bound to signal")
		}
		found = false
		for _, candidate := range layout.Routes {
			if candidate.ID == routeID {
				route, found = candidate, true
			}
		}
		if !found || route.EntryNodeID != d.Placement.EntryNodeID || route.ExitNodeID == "" {
			return invalid("route must exist and start at the oriented signal entry")
		}
		owns := false
		for _, id := range route.BlockIDs {
			owns = owns || id == d.ProtectedBlockID
		}
		if !owns {
			return invalid("route does not contain protected block")
		}
	} else if routeID != "" {
		return invalid("signal has no route bindings")
	}
	type edge struct{ id, a, b string }
	edges := []edge{}
	sections := map[string]TrackSection{}
	owners := map[string]string{}
	turnoutOwners := map[string]string{}
	for _, b := range layout.Blocks {
		for _, id := range b.TrackSectionIDs {
			owners[id] = b.ID
		}
		for _, id := range b.TurnoutIDs {
			turnoutOwners[id] = b.ID
		}
	}
	for _, section := range layout.TrackSections {
		sections[section.ID] = section
		if owners[section.ID] == d.ProtectedBlockID {
			edges = append(edges, edge{"section:" + section.ID, section.NodeAID, section.NodeBID})
		}
	}
	for _, topology := range layout.TurnoutTopologies {
		if turnoutOwners[topology.TurnoutID] != d.ProtectedBlockID {
			continue
		}
		position := route.TurnoutStates[topology.TurnoutID]
		if position == "" {
			return invalid("protected turnout requires an explicit route position")
		}
		ports := map[string]string{}
		for _, port := range topology.Ports {
			ports[port.ID] = port.NodeID
		}
		matched := false
		for _, p := range topology.Positions {
			if p.PositionID != position {
				continue
			}
			matched = true
			for _, c := range p.Connections {
				edges = append(edges, edge{"turnout:" + topology.TurnoutID + ":" + c.PortAID + ":" + c.PortBID, ports[c.PortAID], ports[c.PortBID]})
			}
		}
		if !matched {
			return invalid("route references unknown turnout topology position")
		}
	}
	first, found := sections[d.Placement.TrackSectionID]
	if !found || owners[first.ID] != d.ProtectedBlockID {
		return invalid("missing protected section")
	}
	node := first.NodeBID
	if node == d.Placement.EntryNodeID {
		node = first.NodeAID
	} else if first.NodeAID != d.Placement.EntryNodeID {
		return invalid("invalid orientation")
	}
	visited := map[string]bool{"section:" + first.ID: true}
	for {
		var next *edge
		for i := range edges {
			e := &edges[i]
			if visited[e.id] || e.a != node && e.b != node {
				continue
			}
			if next != nil {
				return invalid("ambiguous continuation in protected block")
			}
			next = e
		}
		if next == nil {
			break
		}
		visited[next.id] = true
		if next.a == node {
			node = next.b
		} else {
			node = next.a
		}
	}
	dependency := SignalDependency{SignalID: signalID, RouteID: routeID, ProtectedBlockID: d.ProtectedBlockID, ExitNodeID: node, Downstream: downstream}
	if downstream.Kind == SignalDownstreamSignal {
		target, found := signals[downstream.SignalID]
		if !found || target.Placement.EntryNodeID != node || visited["section:"+target.Placement.TrackSectionID] && target.ID != d.ID {
			return invalid("downstream is missing, discontinuous or oppositely oriented")
		}
		dependency.NextBlockID = target.ProtectedBlockID
	} else if downstream.Kind != SignalDownstreamTerminal {
		return invalid("explicit downstream required")
	}
	return dependency, nil
}
