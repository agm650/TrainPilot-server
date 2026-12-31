package domain

import (
	"fmt"

	"github.com/agm650/TrainPilot-server/internal/model"
)

func ValidateTurnoutAddressOwnership(turnouts []model.Turnout) error {
	owners := make(map[int]string)
	for _, turnout := range turnouts {
		for _, endpoint := range turnout.Endpoints {
			if owner, exists := owners[endpoint.LinearAddress]; exists && owner != turnout.ID {
				return fmt.Errorf("%w: linear address %d is assigned to turnouts %q and %q", ErrAccessoryAddressConflict, endpoint.LinearAddress, owner, turnout.ID)
			}
			owners[endpoint.LinearAddress] = turnout.ID
		}
	}
	return nil
}

func ValidatePendingTurnoutConfiguration(pendingIDs []string, turnouts []model.Turnout, replace bool) error {
	updated := make(map[string]bool, len(turnouts))
	for _, turnout := range turnouts {
		updated[turnout.ID] = true
	}
	for _, id := range pendingIDs {
		if replace || updated[id] {
			return fmt.Errorf("%w: turnout %q", ErrTurnoutConfigurationPending, id)
		}
	}
	return nil
}

type TurnoutAddressOwner struct {
	TurnoutID     string
	LinearAddress int
}

func ValidateExistingTurnoutAddressOwnership(existing []TurnoutAddressOwner, turnouts []model.Turnout) error {
	replaced := make(map[string]bool, len(turnouts))
	for _, turnout := range turnouts {
		replaced[turnout.ID] = true
	}
	owners := map[int]string{}
	for _, endpoint := range existing {
		if replaced[endpoint.TurnoutID] {
			continue
		}
		if previous, exists := owners[endpoint.LinearAddress]; exists && previous != endpoint.TurnoutID {
			return fmt.Errorf("%w: linear address %d is assigned to turnouts %q and %q", ErrAccessoryAddressConflict, endpoint.LinearAddress, previous, endpoint.TurnoutID)
		}
		owners[endpoint.LinearAddress] = endpoint.TurnoutID
	}
	for _, turnout := range turnouts {
		for _, endpoint := range turnout.Endpoints {
			if owner, exists := owners[endpoint.LinearAddress]; exists && owner != turnout.ID {
				return fmt.Errorf("%w: linear address %d is assigned to turnouts %q and %q", ErrAccessoryAddressConflict, endpoint.LinearAddress, owner, turnout.ID)
			}
			owners[endpoint.LinearAddress] = turnout.ID
		}
	}
	return nil
}

type BlockMembershipPlan struct {
	replace  bool
	included map[string]bool
}

func PlanBlockMemberships(layout model.LayoutDefinition, replace bool) BlockMembershipPlan {
	plan := BlockMembershipPlan{replace: replace, included: make(map[string]bool, len(layout.Blocks))}
	for _, block := range layout.Blocks {
		plan.included[block.ID] = true
	}
	return plan
}

func (p BlockMembershipPlan) ValidateOwner(kind, id, owner string, exists bool) error {
	if p.replace || !exists || p.included[owner] {
		return nil
	}
	return fmt.Errorf("%w: %s %q belongs to omitted block %q", ErrConflict, kind, id, owner)
}
