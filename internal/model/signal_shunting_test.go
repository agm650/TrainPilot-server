package model

import "testing"

func TestShuntingProfileRequiresManualAuthorization(t *testing.T) {
	p := SNCFManoeuvre2Profile()
	if err := ValidateSignalProfile(p); err != nil {
		t.Fatal(err)
	}
	s := signalForProfile(p)
	if err := ValidateSignalDefinition(s, p); err != nil {
		t.Fatal(err)
	}
	state, err := NewSignalState(s, p)
	if err != nil || state.DesiredAspect != "Cv" || state.ReportedAspect != nil {
		t.Fatal(state, err)
	}
	s.Mode = SignalModeAutomatic
	if ValidateSignalDefinition(s, p) == nil {
		t.Fatal("shunting opened without explicit manual request")
	}
	p.Aspects[1].Role = SignalRoleCaution
	if ValidateSignalProfile(p) == nil {
		t.Fatal("invalid shunting roles accepted")
	}
}
