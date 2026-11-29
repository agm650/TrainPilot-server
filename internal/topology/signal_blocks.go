package topology

import "github.com/agm650/TrainPilot-server/internal/model"

type SignalBlockPath struct {
	BlockIDs []string
	Complete bool
}

// TraceSignalBlocks never chooses one branch by ordering or ID. Missing
// detection coverage, an unselected turnout, cycles and forks end knowledge.
func (g *Graph) TraceSignalBlocks(placement model.SignalPlacement, positions map[string]string, exitNode string, maxBlocks int) SignalBlockPath {
	result := SignalBlockPath{}
	section, found := g.TrackSection(placement.TrackSectionID)
	if !found {
		return result
	}
	node := section.NodeBID
	if placement.EntryNodeID == section.NodeBID {
		node = section.NodeAID
	} else if placement.EntryNodeID != section.NodeAID {
		return result
	}
	block, found := g.BlockForTrackSection(section.ID)
	if !found {
		return result
	}
	result.BlockIDs = []string{block.ID}
	visited := map[string]bool{"s:" + section.ID: true}
	seenBlocks := map[string]bool{block.ID: true}
	for steps := 0; steps <= len(g.edges); steps++ {
		if exitNode != "" && node == exitNode {
			result.Complete = true
			return result
		}
		candidates := []Edge{}
		for _, edge := range g.IncidentEdges(node) {
			key := "s:" + edge.TrackSectionID
			if edge.Kind == EdgeKindTurnout {
				key = "t:" + edge.TurnoutID + ":" + edge.PortAID + ":" + edge.PortBID
				if visited[key] {
					continue
				}
				position := positions[edge.TurnoutID]
				if position == "" {
					return result
				}
				matches := false
				for _, id := range edge.PositionIDs {
					matches = matches || id == position
				}
				if !matches {
					continue
				}
			}
			if !visited[key] {
				candidates = append(candidates, edge)
			}
		}
		if len(candidates) == 0 {
			n, _ := g.Node(node)
			result.Complete = exitNode == "" && (n.Kind == model.TopologyNodeBuffer || n.Kind == model.TopologyNodeBoundary)
			return result
		}
		if len(candidates) != 1 {
			return result
		}
		edge := candidates[0]
		key := "s:" + edge.TrackSectionID
		var nextBlock model.BlockDefinition
		if edge.Kind == EdgeKindTurnout {
			key = "t:" + edge.TurnoutID + ":" + edge.PortAID + ":" + edge.PortBID
			nextBlock, found = g.BlockForTurnout(edge.TurnoutID)
		} else {
			nextBlock, found = g.BlockForTrackSection(edge.TrackSectionID)
		}
		if !found {
			return result
		}
		visited[key] = true
		if nextBlock.ID != result.BlockIDs[len(result.BlockIDs)-1] {
			if seenBlocks[nextBlock.ID] {
				return result
			}
			if len(result.BlockIDs) >= maxBlocks {
				return result
			}
			result.BlockIDs = append(result.BlockIDs, nextBlock.ID)
			seenBlocks[nextBlock.ID] = true
		}
		node, _ = edge.Other(node)
	}
	return result
}
