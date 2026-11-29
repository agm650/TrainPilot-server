package model

import "testing"

func TestProtectedBALDistinguishesStopsAndRequiresRoute(t *testing.T) {
	p := SNCFBAL4Profile()
	if err := ValidateSignalProfile(p); err != nil {
		t.Fatal(err)
	}
	c, _ := p.Aspect("C")
	s, _ := p.Aspect("S")
	if p.FallbackAspect != "C" || p.OccupiedBlockAspect() != "S" || len(c.Indications) != 2 || len(s.Indications) != 1 {
		t.Fatal(p)
	}
	d := signalForProfile(p)
	if ValidateSignalDefinition(d, p) == nil {
		t.Fatal("protected BAL without route accepted")
	}
	d.Routes = []SignalRouteBinding{{RouteID: "r", Downstream: d.Downstream}}
	d.Downstream = SignalDownstream{}
	d.Mode = SignalModeAutomatic
	if err := ValidateSignalDefinition(d, p); err != nil {
		t.Fatal(err)
	}
	d.FallbackAspect = "S"
	if ValidateSignalDefinition(d, p) == nil {
		t.Fatal("protective stop bypassed by fallback override")
	}
	bad := NormalizeSignalProfile(p)
	bad.Aspects[1].Role = SignalRoleOther
	if ValidateSignalProfile(bad) == nil {
		t.Fatal("ambiguous stop semantics accepted")
	}
}
