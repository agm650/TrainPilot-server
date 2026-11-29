package model

import (
	"errors"
	"fmt"
	"sort"
)

var ErrInvalidSignalLayout = errors.New("invalid signal layout")

type SignalLayoutValidationError struct{ SignalID, Message string }

func (e *SignalLayoutValidationError) Error() string {
	return fmt.Sprintf("%s: signal %q: %s", ErrInvalidSignalLayout, e.SignalID, e.Message)
}
func (e *SignalLayoutValidationError) Unwrap() error { return ErrInvalidSignalLayout }

// ValidateSignalDefinitions validates complete configuration only. It never
// derives occupancy, aspects or movement authority from topology coverage.
func ValidateSignalDefinitions(layout LayoutDefinition) error {
	invalid := func(id, message string) error { return &SignalLayoutValidationError{SignalID: id, Message: message} }
	profiles := map[string]SignalProfile{}
	decoders := map[string]SignalDecoderProfile{}
	for _, p := range layout.SignalDecoderProfiles {
		if _, found := decoders[p.ID]; found {
			return invalid("", "duplicate decoder profile "+p.ID)
		}
		if err := ValidateSignalDecoderProfile(p); err != nil {
			return invalid("", err.Error())
		}
		decoders[p.ID] = p
	}
	for _, p := range layout.SignalProfiles {
		if _, found := profiles[p.ID]; found {
			return invalid("", "duplicate profile "+p.ID)
		}
		if err := ValidateSignalProfile(p); err != nil {
			return invalid("", err.Error())
		}
		profiles[p.ID] = p
	}
	sections := map[string]TrackSection{}
	for _, section := range layout.TrackSections {
		sections[section.ID] = section
	}
	owners := map[string]string{}
	for _, b := range layout.Blocks {
		for _, id := range b.TrackSectionIDs {
			owners[id] = b.ID
		}
	}
	signals := map[string]SignalDefinition{}
	endpoints := map[struct {
		kind    SignalEndpointKind
		address int
	}]bool{}
	placements := map[SignalPlacement][]SignalDefinition{}
	for _, value := range layout.Signals {
		if value.ProfileConfiguration != nil {
			return invalid(value.ID, "profileConfiguration is API input only")
		}
		if _, found := signals[value.ID]; found {
			return invalid(value.ID, "duplicate signal id")
		}
		p, found := profiles[value.ProfileID]
		if !found {
			return invalid(value.ID, "unknown profile")
		}
		if p.OwnerSignalID != "" && p.OwnerSignalID != value.ID {
			return invalid(value.ID, "profile belongs to another signal")
		}
		if decoder, found := decoders[value.Endpoint.DecoderProfileID]; found {
			if err := ValidateSignalDecoderCompatibility(p, decoder); err != nil {
				return invalid(value.ID, err.Error())
			}
		}
		value, err := ResolveSignalDecoderProfile(value, layout.SignalDecoderProfiles)
		if err != nil {
			return invalid(value.ID, err.Error())
		}
		value, err = NormalizeSignalDefinition(value, p)
		if err != nil {
			return invalid(value.ID, err.Error())
		}
		section, found := sections[value.Placement.TrackSectionID]
		if !found || (value.Placement.EntryNodeID != section.NodeAID && value.Placement.EntryNodeID != section.NodeBID) {
			return invalid(value.ID, "placement is not an oriented section endpoint")
		}
		if owners[section.ID] != value.ProtectedBlockID {
			return invalid(value.ID, "section is not owned by protected block")
		}
		key := struct {
			kind    SignalEndpointKind
			address int
		}{value.Endpoint.Kind, value.Endpoint.LinearAddress}
		if endpoints[key] {
			return invalid(value.ID, "duplicate endpoint")
		}
		endpoints[key] = true
		placements[value.Placement] = append(placements[value.Placement], value)
		signals[value.ID] = value
	}
	for _, p := range layout.SignalProfiles {
		if p.OwnerSignalID != "" {
			owner, found := signals[p.OwnerSignalID]
			if !found || owner.ProfileID != p.ID {
				return invalid(p.OwnerSignalID, "owned profile requires its exclusive signal")
			}
		}
	}
	for _, group := range placements {
		mainCount := 0
		for _, d := range group {
			if d.MainSignalID == "" {
				mainCount++
			}
		}
		if len(group) > 1 && mainCount != 1 {
			return invalid(group[0].ID, "shared placement requires one main signal and explicitly associated indicators")
		}
	}
	for _, value := range layout.Signals {
		if value.MainSignalID != "" {
			main, found := signals[value.MainSignalID]
			if !found || main.MainSignalID != "" || profiles[main.ProfileID].RuleSetID == SignalRuleSetDirection3 || main.Placement != value.Placement || main.ProtectedBlockID != value.ProtectedBlockID {
				return invalid(value.ID, "main signal must exist at the same oriented placement and cannot be an indicator")
			}
		}
		bindings := value.Routes
		if len(bindings) == 0 {
			bindings = []SignalRouteBinding{{Downstream: value.Downstream}}
		}
		for _, binding := range bindings {
			if target, found := signals[binding.Downstream.SignalID]; found && profiles[target.ProfileID].RuleSetID == SignalRuleSetDirection3 {
				return invalid(value.ID, "a direction indicator cannot be a movement signal downstream")
			}
			if _, err := ResolveSignalDependency(layout, value.ID, binding.RouteID); err != nil {
				return err
			}
		}
		if err := validateSignalRuleReferences(layout, value, profiles[value.ProfileID], signals, profiles); err != nil {
			return invalid(value.ID, err.Error())
		}
	}
	if err := validateSignalRuleCycles(signals, profiles); err != nil {
		return err
	}
	return nil
}

// UnsignalledBlockIDs exposes incomplete signalling coverage without implying
// that the corresponding blocks are free or safe to traverse.
func UnsignalledBlockIDs(layout LayoutDefinition) []string {
	protected := map[string]bool{}
	for _, signal := range layout.Signals {
		protected[signal.ProtectedBlockID] = true
	}
	result := []string{}
	for _, block := range layout.Blocks {
		if !protected[block.ID] {
			result = append(result, block.ID)
		}
	}
	sort.Strings(result)
	return result
}
