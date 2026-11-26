package model

import (
	"testing"
)

func TestDecoderBindingsAreIndependentAndLegacyCodesRetained(t *testing.T) {
	p := SNCFBAL3WithDarkProfile()
	if err := ValidateSignalProfile(p); err != nil {
		t.Fatal(err)
	}
	s := signalForProfile(p)
	s.Endpoint.AspectCodes = nil
	s.Endpoint.DecoderProfileID = ATtiny85TargetAProfile().ID
	s.Endpoint.AspectBindings = map[SignalAspectID]string{"S": "STOP", "A": "WARNING", "VL": "CLEAR", "DARK": "DARK"}
	resolved, err := ResolveSignalDecoderProfile(s, []SignalDecoderProfile{ATtiny85TargetAProfile()})
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateSignalDefinition(resolved, p); err != nil {
		t.Fatal(err)
	}
	if resolved.Endpoint.AspectCodes["S"] != 0 || resolved.Endpoint.AspectCodes["VL"] != 1 || resolved.Endpoint.AspectCodes["A"] != 2 || resolved.Endpoint.AspectCodes["DARK"] != 3 {
		t.Fatal(resolved)
	}
	if s.Endpoint.AspectCodes != nil {
		t.Fatal("resolver mutated input")
	}
	resolved.Endpoint.AspectBindings["S"] = "DARK"
	if s.Endpoint.AspectBindings["S"] != "STOP" {
		t.Fatal("shared mutable bindings")
	}
	legacy := signalForProfile(SNCFBAL3Profile())
	if _, err := ResolveSignalDecoderProfile(legacy, nil); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"missing-profile", "missing-binding", "unknown-function", "override", "duplicate-code", "oversize"} {
		t.Run(kind, func(t *testing.T) {
			d := ATtiny85TargetAProfile()
			value := s
			value.Endpoint.AspectBindings = map[SignalAspectID]string{"S": "STOP", "A": "WARNING", "VL": "CLEAR", "DARK": "DARK"}
			profiles := []SignalDecoderProfile{d}
			switch kind {
			case "missing-profile":
				profiles = nil
			case "missing-binding":
				value.Endpoint.AspectBindings = nil
			case "unknown-function":
				value.Endpoint.AspectBindings["S"] = "unknown"
			case "override":
				value.Endpoint.AspectCodes = map[SignalAspectID]int{"S": 9}
			case "duplicate-code":
				d.AspectCodes["CLEAR"] = 0
			case "oversize":
				d.AspectCodes["DARK"] = 256
			}
			if _, err := ResolveSignalDecoderProfile(value, profiles); err == nil {
				t.Fatal("invalid binding accepted")
			}
		})
	}
}

func TestBALManualDarkDoesNotRelaxAutomaticRoleValidation(t *testing.T) {
	p := SNCFBAL3WithDarkProfile()
	if err := ValidateSignalProfile(p); err != nil {
		t.Fatal(err)
	}
	p.Aspects[3].ManualOnly = false
	if err := ValidateSignalProfile(p); err == nil {
		t.Fatal("automatic dark accepted")
	}
	p = SNCFBAL3WithDarkProfile()
	p.Aspects[0].ManualOnly = true
	if err := ValidateSignalProfile(p); err == nil {
		t.Fatal("automatic stop removed")
	}
}
