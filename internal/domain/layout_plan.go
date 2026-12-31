package domain

import (
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/presentation"
	"github.com/agm650/TrainPilot-server/internal/topology"
)

// NormalizeLayoutRequest only validates request-local data. Preconditions
// involving current state must be decided after reading inside the write unit.
func NormalizeLayoutRequest(layout model.LayoutDefinition) (model.LayoutDefinition, error) {
	turnouts := make([]model.Turnout, len(layout.Turnouts))
	for i, turnout := range layout.Turnouts {
		normalized, err := model.NormalizeTurnout(turnout)
		if err != nil {
			return model.LayoutDefinition{}, err
		}
		turnouts[i] = normalized
	}
	layout.Turnouts = turnouts
	graph, err := topology.Build(layout)
	if err != nil {
		return model.LayoutDefinition{}, err
	}
	if err := topology.RouteValidationErrors(topology.ValidateRouteDefinitions(graph, layout.Routes, turnouts)); err != nil {
		return model.LayoutDefinition{}, err
	}
	if err := ValidateTurnoutAddressOwnership(turnouts); err != nil {
		return model.LayoutDefinition{}, err
	}
	return layout, nil
}

type LayoutMutationPlan struct {
	Layout       model.LayoutDefinition
	Presentation model.LayoutPresentation
}

// PlanLayoutWrite never reads persistence. Its current values must come from
// the same transaction that applies the returned plan and integrity constraints.
func PlanLayoutWrite(current model.LayoutDefinition, drawing model.LayoutPresentation, incoming model.LayoutDefinition, replace bool, version int) (LayoutMutationPlan, error) {
	if err := GuardLegacyAnchors(current, drawing, incoming, replace, version); err != nil {
		return LayoutMutationPlan{}, err
	}
	incoming = CascadeSectionSignals(current, incoming, replace)
	resources, err := EffectivePresentationResources(current, incoming, replace)
	if err != nil {
		return LayoutMutationPlan{}, err
	}
	p, err := EffectiveLayoutPresentation(drawing, incoming.Presentation, replace)
	if err != nil {
		return LayoutMutationPlan{}, err
	}
	p, err = presentation.Resolve(p, resources)
	if err != nil {
		return LayoutMutationPlan{}, err
	}
	return LayoutMutationPlan{Layout: incoming, Presentation: p}, nil
}
