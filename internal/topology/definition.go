package topology

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/agm650/TrainPilot-server/internal/model"
)

type signallingContent struct {
	RouteDefinitions      []model.RouteDefinition      `json:"routeDefinitions,omitempty"`
	SignalDecoderProfiles []model.SignalDecoderProfile `json:"signalDecoderProfiles,omitempty"`
	SignalProfiles        []model.SignalProfile        `json:"signalProfiles,omitempty"`
	Signals               []model.SignalDefinition     `json:"signals,omitempty"`
}

type definitionContent struct {
	Nodes             []model.TopologyNode    `json:"nodes"`
	TrackSections     []model.TrackSection    `json:"trackSections"`
	TurnoutTopologies []model.TurnoutTopology `json:"turnoutTopologies"`
	Blocks            []model.BlockDefinition `json:"blocks"`
}

// DefinitionFromLayout validates and canonicalizes the public topology. Its
// revision depends only on persisted physical topology and block membership.
func DefinitionFromLayout(layout model.LayoutDefinition) (model.TopologyDefinition, error) {
	graph, err := Build(layout)
	if err != nil {
		return model.TopologyDefinition{}, err
	}
	if err := model.ValidateSignalDefinitions(layout); err != nil {
		return model.TopologyDefinition{}, err
	}
	metadata := signallingContent{SignalProfiles: slices.Clone(layout.SignalProfiles), Signals: slices.Clone(layout.Signals)}
	metadata.SignalDecoderProfiles = slices.Clone(layout.SignalDecoderProfiles)
	slices.SortFunc(metadata.SignalDecoderProfiles, func(a, b model.SignalDecoderProfile) int { return cmp.Compare(a.ID, b.ID) })
	for i, p := range metadata.SignalDecoderProfiles {
		metadata.SignalDecoderProfiles[i] = model.NormalizeSignalDecoderProfile(p)
	}
	content := definitionContent{
		Nodes:             graph.Nodes(),
		TrackSections:     graph.TrackSections(),
		TurnoutTopologies: graph.TurnoutTopologies(),
		Blocks:            graph.Blocks(),
	}
	slices.SortFunc(metadata.SignalProfiles, func(a, b model.SignalProfile) int { return cmp.Compare(a.ID, b.ID) })
	slices.SortFunc(metadata.Signals, func(a, b model.SignalDefinition) int { return cmp.Compare(a.ID, b.ID) })
	for i, p := range metadata.SignalProfiles {
		metadata.SignalProfiles[i] = model.NormalizeSignalProfile(p)
	}
	if len(metadata.Signals) > 0 {
		for _, d := range metadata.Signals {
			if len(d.Routes) > 0 {
				metadata.RouteDefinitions = slices.Clone(layout.Routes)
				break
			}
		}
		slices.SortFunc(metadata.RouteDefinitions, func(a, b model.RouteDefinition) int { return cmp.Compare(a.ID, b.ID) })
		for i, r := range metadata.RouteDefinitions {
			r.TurnoutStates = maps.Clone(r.TurnoutStates)
			if r.TurnoutStates == nil {
				r.TurnoutStates = map[string]string{}
			}
			r.BlockIDs = slices.Clone(r.BlockIDs)
			slices.Sort(r.BlockIDs)
			r.ConflictRouteIDs = slices.Clone(r.ConflictRouteIDs)
			slices.Sort(r.ConflictRouteIDs)
			metadata.RouteDefinitions[i] = r
		}
	}
	for i, value := range metadata.Signals {
		value.Routes = slices.Clone(value.Routes)
		slices.SortFunc(value.Routes, func(a, b model.SignalRouteBinding) int { return cmp.Compare(a.RouteID, b.RouteID) })
		value, _ = model.ResolveSignalDecoderProfile(value, metadata.SignalDecoderProfiles)
		for _, p := range metadata.SignalProfiles {
			if value.ProfileID == p.ID {
				value, _ = model.NormalizeSignalDefinition(value, p)
				break
			}
		}
		metadata.Signals[i] = value
	}
	for topologyIndex := range content.TurnoutTopologies {
		item := &content.TurnoutTopologies[topologyIndex]
		if item.Ports == nil {
			item.Ports = []model.TurnoutPort{}
		}
		if item.Positions == nil {
			item.Positions = []model.TurnoutTopologyPosition{}
		}
		for positionIndex := range item.Positions {
			if item.Positions[positionIndex].Connections == nil {
				item.Positions[positionIndex].Connections = []model.PortConnection{}
			}
		}
	}
	for index := range content.Blocks {
		if content.Blocks[index].TrackSectionIDs == nil {
			content.Blocks[index].TrackSectionIDs = []string{}
		}
		if content.Blocks[index].TurnoutIDs == nil {
			content.Blocks[index].TurnoutIDs = []string{}
		}
	}
	encoded, err := json.Marshal(content)
	if err != nil {
		return model.TopologyDefinition{}, fmt.Errorf("encode topology revision: %w", err)
	}
	signalRevision := ""
	if len(metadata.SignalProfiles) > 0 || len(metadata.Signals) > 0 || len(metadata.SignalDecoderProfiles) > 0 {
		data, err := json.Marshal(metadata)
		if err != nil {
			return model.TopologyDefinition{}, err
		}
		checksum := sha256.Sum256(data)
		signalRevision = hex.EncodeToString(checksum[:])
	}
	digest := sha256.Sum256(encoded)
	return model.TopologyDefinition{
		RouteDefinitions: metadata.RouteDefinitions, SignallingRevision: signalRevision, SignalProfiles: metadata.SignalProfiles, Signals: metadata.Signals, SignalDecoderProfiles: metadata.SignalDecoderProfiles,
		Revision:          hex.EncodeToString(digest[:]),
		Nodes:             content.Nodes,
		TrackSections:     content.TrackSections,
		TurnoutTopologies: content.TurnoutTopologies,
		Blocks:            content.Blocks,
	}, nil
}

// BuildDefinition validates a public topology response against the referenced
// turnout definitions and returns its static graph.
func BuildDefinition(definition model.TopologyDefinition, turnouts []model.Turnout) (*Graph, error) {
	layout := model.LayoutDefinition{
		SignalProfiles: definition.SignalProfiles, Signals: definition.Signals, SignalDecoderProfiles: definition.SignalDecoderProfiles,
		Routes:            definition.RouteDefinitions,
		Blocks:            definition.Blocks,
		Turnouts:          turnouts,
		TopologyNodes:     definition.Nodes,
		TrackSections:     definition.TrackSections,
		TurnoutTopologies: definition.TurnoutTopologies,
	}
	canonical, err := DefinitionFromLayout(layout)
	if err != nil {
		return nil, err
	}
	if definition.Revision != canonical.Revision || definition.SignallingRevision != canonical.SignallingRevision {
		return nil, fmt.Errorf("%w: topology revision mismatch", ErrInvalidGraph)
	}
	return Build(layout)
}
