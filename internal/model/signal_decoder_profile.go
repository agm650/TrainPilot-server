package model

import (
	"fmt"
	"maps"
)

// A decoder profile names hardware functions, independently of country,
// signalling rules, placement and address. Bindings connect logical aspects
// (e.g. S/A/VL) to hardware functions (e.g. STOP/WARNING/CLEAR).
type SignalDecoderProfile struct {
	ID           string                     `json:"id"`
	Name         string                     `json:"name"`
	AspectCodes  map[string]int             `json:"aspectCodes"`
	Capabilities *SignalDecoderCapabilities `json:"capabilities,omitempty"`
}

// Optional declarations describe the configured decoder, not the station.
// Omission preserves legacy mappings without claiming verified lamp capacity.
type SignalDecoderCapabilities struct {
	MaxLights  int  `json:"maxLights"`
	MaxTargets int  `json:"maxTargets"`
	Flashing   bool `json:"flashing"`
}

func NormalizeSignalDecoderProfile(p SignalDecoderProfile) SignalDecoderProfile {
	p.AspectCodes = maps.Clone(p.AspectCodes)
	if p.Capabilities != nil {
		capabilities := *p.Capabilities
		p.Capabilities = &capabilities
	}
	return p
}

func ATtiny85TargetAProfile() SignalDecoderProfile {
	return SignalDecoderProfile{ID: "ATTINY85_TARGET_A", Name: "Cible A / ATtiny85",
		AspectCodes: map[string]int{"STOP": 0, "CLEAR": 1, "WARNING": 2, "DARK": 3}}
}

func ValidateSignalDecoderProfile(p SignalDecoderProfile) error {
	invalid := func(message string) error {
		return fmt.Errorf("%w: decoder profile: %s", ErrInvalidSignalProfile, message)
	}
	if !validSignalID(p.ID) || !validSignalID(p.Name) || len(p.AspectCodes) == 0 {
		return invalid("id, name and aspect codes are required")
	}
	if c := p.Capabilities; c != nil && (c.MaxLights < 1 || c.MaxLights > MaxSignalLights || c.MaxTargets < 1 || c.MaxTargets > c.MaxLights) {
		return invalid("capacity requires 1..9 lights and 1..maxLights targets")
	}
	used := map[int]bool{}
	for id, code := range p.AspectCodes {
		if !validSignalID(id) || code < MinSignalAspectCode || code > MaxSignalAspectCode || used[code] {
			return invalid("invalid or duplicate aspect code")
		}
		used[code] = true
	}
	return nil
}

func ValidateSignalDecoderCompatibility(p SignalProfile, decoder SignalDecoderProfile) error {
	c := decoder.Capabilities
	if c == nil {
		return nil
	}
	if len(p.Lights) > c.MaxLights || len(p.Targets) > c.MaxTargets {
		return fmt.Errorf("%w: profile exceeds decoder light or target capacity", ErrInvalidSignal)
	}
	for _, aspect := range p.Aspects {
		for _, light := range aspect.Indications {
			if light.State == SignalLightFlashing && !c.Flashing {
				return fmt.Errorf("%w: decoder does not support flashing", ErrInvalidSignal)
			}
		}
	}
	return nil
}

// ResolveSignalDecoderProfile owns all endpoint maps. Legacy inline mappings
// remain valid. Resolved codes are exposed for older clients but cannot silently
// override a referenced profile. Profile edits require cloning once in use.
func ResolveSignalDecoderProfile(s SignalDefinition, profiles []SignalDecoderProfile) (SignalDefinition, error) {
	e := s.Endpoint
	e.AspectCodes = maps.Clone(e.AspectCodes)
	e.AspectBindings = maps.Clone(e.AspectBindings)
	s.Endpoint = e
	if e.DecoderProfileID == "" {
		if len(e.AspectBindings) != 0 {
			return s, fmt.Errorf("%w: aspect bindings require a decoder profile", ErrInvalidSignal)
		}
		return s, nil
	}
	for _, p := range profiles {
		if p.ID != e.DecoderProfileID {
			continue
		}
		if err := ValidateSignalDecoderProfile(p); err != nil {
			return s, err
		}
		if len(e.AspectBindings) == 0 {
			return s, fmt.Errorf("%w: decoder aspect bindings are required", ErrInvalidSignal)
		}
		codes := make(map[SignalAspectID]int, len(e.AspectBindings))
		for aspect, function := range e.AspectBindings {
			code, ok := p.AspectCodes[function]
			if !ok || !validSignalID(string(aspect)) {
				return s, fmt.Errorf("%w: unknown decoder function %q", ErrInvalidSignal, function)
			}
			codes[aspect] = code
		}
		if len(e.AspectCodes) > 0 && !maps.Equal(e.AspectCodes, codes) {
			return s, fmt.Errorf("%w: inline codes disagree with decoder profile", ErrInvalidSignal)
		}
		s.Endpoint.AspectCodes = codes
		return s, nil
	}
	return s, fmt.Errorf("%w: unknown decoder profile %q", ErrInvalidSignal, e.DecoderProfileID)
}

// SNCFBAL3WithDarkProfile keeps three automatic roles and a manual dark aspect.
func SNCFBAL3WithDarkProfile() SignalProfile {
	p := SNCFBAL3Profile()
	p.ID, p.Name = "SNCF_BAL_3_DARK", "SNCF BAL trois feux et extinction manuelle"
	p.Aspects = append(p.Aspects, SignalAspect{ID: "DARK", Name: "Extinction", Role: SignalRoleOther, ManualOnly: true, Indications: []SignalLightIndication{}})
	return p
}
