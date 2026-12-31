package domain

import (
	"fmt"

	"github.com/agm650/TrainPilot-server/internal/model"
)

func EffectivePresentationResources(current, incoming model.LayoutDefinition, replace bool) (model.LayoutDefinition, error) {
	if replace {
		return incoming, nil
	}
	var err error
	current.SignalProfiles, err = mergePresentationItems(current.SignalProfiles, incoming.SignalProfiles, "signal profile", func(p model.SignalProfile) string { return p.ID })
	if err != nil {
		return current, err
	}
	current.SignalDecoderProfiles, err = mergePresentationItems(current.SignalDecoderProfiles, incoming.SignalDecoderProfiles, "decoder profile", func(p model.SignalDecoderProfile) string { return p.ID })
	if err != nil {
		return current, err
	}
	current.Routes, err = mergePresentationItems(current.Routes, incoming.Routes, "route", func(r model.RouteDefinition) string { return r.ID })
	if err != nil {
		return current, err
	}
	current.TurnoutTopologies, err = mergePresentationItems(current.TurnoutTopologies, incoming.TurnoutTopologies, "turnout topology", func(t model.TurnoutTopology) string { return t.TurnoutID })
	if err != nil {
		return current, err
	}
	current.Signals, err = mergePresentationItems(current.Signals, incoming.Signals, "signal", func(v model.SignalDefinition) string { return v.ID })
	if err != nil {
		return model.LayoutDefinition{}, err
	}
	current.TopologyNodes, err = mergePresentationItems(current.TopologyNodes, incoming.TopologyNodes, "node", func(item model.TopologyNode) string { return item.ID })
	if err != nil {
		return model.LayoutDefinition{}, err
	}
	current.TrackSections, err = mergePresentationItems(current.TrackSections, incoming.TrackSections, "track section", func(item model.TrackSection) string { return item.ID })
	if err != nil {
		return model.LayoutDefinition{}, err
	}
	current.Turnouts, err = mergePresentationItems(current.Turnouts, incoming.Turnouts, "turnout", func(item model.Turnout) string { return item.ID })
	if err != nil {
		return model.LayoutDefinition{}, err
	}
	current.Blocks, err = mergePresentationItems(current.Blocks, incoming.Blocks, "block", func(item model.BlockDefinition) string { return item.ID })
	return current, err
}

func EffectiveLayoutPresentation(current model.LayoutPresentation, incoming *model.LayoutPresentation, replace bool) (model.LayoutPresentation, error) {
	if replace {
		if incoming == nil {
			return model.EmptyLayoutPresentation(), nil
		}
		return model.NormalizeLayoutPresentation(*incoming), nil
	}
	if incoming == nil {
		return current, nil
	}
	if incoming.CoordinateSystem != "" {
		current.CoordinateSystem = incoming.CoordinateSystem
	}
	if incoming.GridSpacing != 0 {
		current.GridSpacing = incoming.GridSpacing
	}
	var err error
	current.Signals, err = mergePresentationItems(current.Signals, incoming.Signals, "signal symbol", func(v model.LayoutSignalPosition) string { return v.SignalID })
	if err != nil {
		return model.LayoutPresentation{}, err
	}
	current.Nodes, err = mergePresentationItems(current.Nodes, incoming.Nodes, "node", func(item model.LayoutNodePosition) string { return item.NodeID })
	if err != nil {
		return model.LayoutPresentation{}, err
	}
	current.TrackSections, err = mergePresentationItems(current.TrackSections, incoming.TrackSections, "track section", func(item model.LayoutTrackPath) string { return item.TrackSectionID })
	if err != nil {
		return model.LayoutPresentation{}, err
	}
	current.Turnouts, err = mergePresentationItems(current.Turnouts, incoming.Turnouts, "turnout", func(item model.LayoutTurnoutPosition) string { return item.TurnoutID })
	if err != nil {
		return model.LayoutPresentation{}, err
	}
	current.Blocks, err = mergePresentationItems(current.Blocks, incoming.Blocks, "block", func(item model.LayoutBlockStyle) string { return item.BlockID })
	return current, err
}

func mergePresentationItems[T any](current, incoming []T, kind string, id func(T) string) ([]T, error) {
	merged := append([]T{}, current...)
	index := make(map[string]int, len(merged))
	for i, item := range merged {
		index[id(item)] = i
	}
	seen := make(map[string]bool, len(incoming))
	for _, item := range incoming {
		key := id(item)
		if seen[key] {
			return nil, fmt.Errorf("%w: duplicate %s %q", model.ErrInvalidLayoutPresentation, kind, key)
		}
		seen[key] = true
		if i, exists := index[key]; exists {
			merged[i] = item
		} else {
			index[key] = len(merged)
			merged = append(merged, item)
		}
	}
	return merged, nil
}
