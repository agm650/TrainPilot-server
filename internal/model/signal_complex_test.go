package model

import (
	"math"
	"testing"
)

func TestComplexSignalDecoderCapacityAndCombinations(t *testing.T) {
	p := Decorative9Profile()
	p.Targets = append(p.Targets, SignalTarget{ID: "second"})
	p.Lights[8].TargetID = "second"
	p.Aspects[1].Indications[8].State = SignalLightFlashing
	if err := ValidateSignalProfile(p); err != nil {
		t.Fatal(err)
	}
	d := SignalDecoderProfile{ID: "custom", Name: "Nine lights", AspectCodes: map[string]int{"dark": 3, "combined": 27},
		Capabilities: &SignalDecoderCapabilities{MaxLights: 9, MaxTargets: 2, Flashing: true}}
	if err := ValidateSignalDecoderCompatibility(p, d); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"lights", "targets", "flashing", "duplicate-code", "bad-capacity", "bad-target-capacity"} {
		t.Run(kind, func(t *testing.T) {
			bad := NormalizeSignalDecoderProfile(d)
			switch kind {
			case "lights":
				bad.Capabilities.MaxLights = 8
			case "targets":
				bad.Capabilities.MaxTargets = 1
			case "flashing":
				bad.Capabilities.Flashing = false
			case "duplicate-code":
				bad.AspectCodes["combined"] = 3
			case "bad-capacity":
				bad.Capabilities.MaxLights = 10
			case "bad-target-capacity":
				bad.Capabilities.MaxTargets = 10
			}
			if ValidateSignalDecoderProfile(bad) == nil && ValidateSignalDecoderCompatibility(p, bad) == nil {
				t.Fatal("incompatible decoder accepted")
			}
		})
	}
	for _, kind := range []string{"unknown", "duplicate", "position"} {
		t.Run(kind, func(t *testing.T) {
			bad := NormalizeSignalProfile(p)
			switch kind {
			case "unknown":
				bad.Aspects[1].Indications[0].LightID = "missing"
			case "duplicate":
				bad.Aspects[1].Indications = append(bad.Aspects[1].Indications, bad.Aspects[1].Indications[0])
			case "position":
				bad.Lights[0].Position.X = math.Inf(1)
			}
			if ValidateSignalProfile(bad) == nil {
				t.Fatal("invalid combination accepted")
			}
		})
	}
	if p.Lights[0].Position.X != 0 || d.Capabilities.MaxLights != 9 {
		t.Fatal("normalization aliases mutable metadata")
	}
	s := signalForProfile(p)
	s.Mode = SignalModeAutomatic
	if ValidateSignalDefinition(s, p) == nil {
		t.Fatal("decorative profile acquired automatic rules")
	}
	if err := ValidateSignalProfile(SNCFBAL3Profile()); err != nil {
		t.Fatal(err)
	}
	// Legacy profiles do not acquire an invented capacity or flashing guarantee.
	if err := ValidateSignalDecoderCompatibility(p, ATtiny85TargetAProfile()); err != nil {
		t.Fatal(err)
	}
}
