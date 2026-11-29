package store

import (
	"context"
	"maps"
	"slices"

	"github.com/agm650/TrainPilot-server/internal/model"
)

type LayoutImportEffects struct {
	DeletedSignalIDs []string `json:"deletedSignalIds"`
}
type LayoutImportPlan struct {
	Effects  LayoutImportEffects
	Retiring []model.SignalDefinition
}

// Only existing signals left on an actually removed section are cascaded.
// A new bad reference or an explicit reassignment remains subject to validation.
func cascadeSectionSignals(current, incoming model.LayoutDefinition, replace bool) model.LayoutDefinition {
	if !replace {
		return incoming
	}
	sections := map[string]bool{}
	oldSections := map[string]bool{}
	old := map[string]model.SignalDefinition{}
	deleted := map[string]bool{}
	counts := map[string]bool{}
	for _, s := range incoming.Signals {
		if counts[s.ID] {
			return incoming
		}
		counts[s.ID] = true
	}
	for _, s := range incoming.TrackSections {
		sections[s.ID] = true
	}
	for _, s := range current.TrackSections {
		oldSections[s.ID] = true
	}
	for _, s := range current.Signals {
		old[s.ID] = s
	}
	for _, s := range current.Signals {
		deleted[s.ID] = true
	}
	for _, s := range incoming.Signals {
		prior, exists := old[s.ID]
		if exists && prior.Placement.TrackSectionID == s.Placement.TrackSectionID && oldSections[s.Placement.TrackSectionID] && !sections[s.Placement.TrackSectionID] {
			continue
		}
		delete(deleted, s.ID)
	}
	for changed := true; changed; {
		changed = false
		for _, s := range incoming.Signals {
			if _, exists := old[s.ID]; exists && !deleted[s.ID] && s.MainSignalID != "" && deleted[s.MainSignalID] {
				deleted[s.ID] = true
				changed = true
			}
		}
	}
	incoming.Signals = slices.DeleteFunc(slices.Clone(incoming.Signals), func(s model.SignalDefinition) bool { return deleted[s.ID] })
	incoming.SignalProfiles = slices.DeleteFunc(slices.Clone(incoming.SignalProfiles), func(p model.SignalProfile) bool { return p.OwnerSignalID != "" && deleted[p.OwnerSignalID] })
	if incoming.Presentation != nil {
		p := *incoming.Presentation
		p.Signals = slices.DeleteFunc(slices.Clone(p.Signals), func(s model.LayoutSignalPosition) bool { return deleted[s.SignalID] })
		incoming.Presentation = &p
	}
	return incoming
}

func guardLegacyAnchors(current model.LayoutDefinition, p model.LayoutPresentation, incoming model.LayoutDefinition, replace bool, version int) error {
	if version == 0 || version >= 16 {
		return nil
	}
	anchored := map[string]bool{}
	sections := map[string]bool{}
	nodes := map[string]bool{}
	profiles := map[string]bool{}
	decoders := map[string]bool{}
	for _, s := range p.Signals {
		if s.Anchor != nil {
			anchored[s.SignalID] = true
			sections[s.Anchor.TrackSectionID] = true
		}
	}
	if len(anchored) == 0 {
		return nil
	}
	if replace {
		return ErrSignalAnchorUpgradeRequired
	}
	for _, s := range current.TrackSections {
		if sections[s.ID] {
			nodes[s.NodeAID] = true
			nodes[s.NodeBID] = true
		}
	}
	for _, s := range current.Signals {
		if anchored[s.ID] {
			profiles[s.ProfileID] = true
			decoders[s.Endpoint.DecoderProfileID] = true
		}
	}
	for _, s := range incoming.Signals {
		if anchored[s.ID] {
			return ErrSignalAnchorUpgradeRequired
		}
	}
	for _, s := range incoming.TrackSections {
		if sections[s.ID] {
			return ErrSignalAnchorUpgradeRequired
		}
	}
	for _, n := range incoming.TopologyNodes {
		if nodes[n.ID] {
			return ErrSignalAnchorUpgradeRequired
		}
	}
	for _, p := range incoming.SignalProfiles {
		if profiles[p.ID] {
			return ErrSignalAnchorUpgradeRequired
		}
	}
	for _, p := range incoming.SignalDecoderProfiles {
		if decoders[p.ID] {
			return ErrSignalAnchorUpgradeRequired
		}
	}
	if p := incoming.Presentation; p != nil {
		for _, s := range p.Signals {
			if anchored[s.SignalID] {
				return ErrSignalAnchorUpgradeRequired
			}
		}
		for _, s := range p.TrackSections {
			if sections[s.TrackSectionID] {
				return ErrSignalAnchorUpgradeRequired
			}
		}
		for _, n := range p.Nodes {
			if nodes[n.NodeID] {
				return ErrSignalAnchorUpgradeRequired
			}
		}
	}
	return nil
}

func layoutRetirements(old, next []model.SignalDefinition) LayoutImportPlan {
	plan := LayoutImportPlan{Effects: LayoutImportEffects{DeletedSignalIDs: []string{}}}
	remaining := map[string]model.SignalDefinition{}
	for _, s := range next {
		remaining[s.ID] = s
	}
	for _, s := range old {
		n, exists := remaining[s.ID]
		if !exists {
			plan.Effects.DeletedSignalIDs = append(plan.Effects.DeletedSignalIDs, s.ID)
		}
		if !exists || s.Endpoint.Kind != n.Endpoint.Kind || s.Endpoint.LinearAddress != n.Endpoint.LinearAddress || s.FallbackAspect != n.FallbackAspect || !maps.Equal(s.Endpoint.AspectCodes, n.Endpoint.AspectCodes) {
			plan.Retiring = append(plan.Retiring, s)
		}
	}
	slices.Sort(plan.Effects.DeletedSignalIDs)
	slices.SortFunc(plan.Retiring, func(a, b model.SignalDefinition) int {
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	return plan
}

func (s *Store) PlanLayoutImport(ctx context.Context, layout model.LayoutDefinition, replace bool, version int) (plan LayoutImportPlan, err error) {
	err = s.importLayoutVersion(ctx, layout, replace, true, version, &plan)
	if err == errLayoutDryRun {
		err = nil
	}
	return
}

func (s *Store) ImportLayoutVersion(ctx context.Context, layout model.LayoutDefinition, replace bool, version int) error {
	return s.importLayoutVersion(ctx, layout, replace, false, version, nil)
}
