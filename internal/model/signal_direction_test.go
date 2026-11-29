package model

import "testing"

func TestDirectionProfileAndSharedMastValidation(t *testing.T) {
	p := SNCFTID3Profile()
	if err := ValidateSignalProfile(p); err != nil {
		t.Fatal(err)
	}
	for i, id := range []SignalAspectID{"OFF", "D1", "D2", "D3"} {
		a, found := p.Aspect(id)
		if !found || len(a.Indications) != i || i > 0 && a.Role != SignalRoleOther {
			t.Fatal(id, a)
		}
	}
	l := signalLineLayout()
	l.SignalProfiles = append(l.SignalProfiles, p)
	l.Routes = []RouteDefinition{{ID: "r", EntryNodeID: "a", ExitNodeID: "c", BlockIDs: []string{"block-a", "block-b"}}}
	d := l.Signals[0]
	d.ID, d.ProfileID, d.MainSignalID, d.Mode, d.FallbackAspect = "tid", p.ID, l.Signals[0].ID, SignalModeAutomatic, "OFF"
	d.Endpoint = SignalEndpoint{Kind: SignalEndpointDCCExtended, LinearAddress: 20, AspectCodes: map[SignalAspectID]int{"OFF": 8, "D1": 19, "D2": 27, "D3": 35}}
	d.Downstream = SignalDownstream{}
	d.Routes = []SignalRouteBinding{{RouteID: "r", Indication: "D2", Downstream: SignalDownstream{Kind: SignalDownstreamTerminal, Aspect: "OFF"}}}
	l.Signals = append(l.Signals, d)
	if err := ValidateSignalDefinitions(l); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"missing-main", "self-main", "unassociated", "different-placement", "unknown-direction", "movement-role", "no-route", "downstream-indicator"} {
		t.Run(kind, func(t *testing.T) {
			bad := l
			bad.Signals = append([]SignalDefinition{}, l.Signals...)
			bad.Signals[2].Routes = append([]SignalRouteBinding{}, d.Routes...)
			switch kind {
			case "missing-main":
				bad.Signals[2].MainSignalID = "missing"
			case "self-main":
				bad.Signals[2].MainSignalID = "tid"
			case "unassociated":
				bad.Signals[2].MainSignalID = ""
			case "different-placement":
				bad.Signals[2].Placement.EntryNodeID = "b"
			case "unknown-direction":
				bad.Signals[2].Routes[0].Indication = "unknown"
			case "movement-role":
				bad.Signals[2].Routes[0].Indication = "OFF"
			case "no-route":
				bad.Signals[2].Routes = nil
				bad.Signals[2].Downstream = SignalDownstream{Kind: SignalDownstreamTerminal, Aspect: "OFF"}
			case "downstream-indicator":
				bad.Signals[1].Downstream = SignalDownstream{Kind: SignalDownstreamSignal, SignalID: "tid"}
			}
			if ValidateSignalDefinitions(bad) == nil {
				t.Fatal("invalid direction association accepted")
			}
		})
	}
	bad := NormalizeSignalProfile(p)
	bad.Aspects[1].Role = SignalRoleProceed
	if ValidateSignalProfile(bad) == nil {
		t.Fatal("direction acquired movement role")
	}
}
