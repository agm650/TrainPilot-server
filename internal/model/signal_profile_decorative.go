package model

import "fmt"

const SignalProfileDecorative9 = "DECORATIVE_9"

// Decorative9Profile is a configurable example, without an automatic ruleset.
// Hardware codes are intentionally supplied separately by the installer.
func Decorative9Profile() SignalProfile {
	p := SignalProfile{ID: SignalProfileDecorative9, Name: "Cible décorative neuf feux", FallbackAspect: "DARK",
		Targets: []SignalTarget{{ID: "main"}},
		Aspects: []SignalAspect{{ID: "DARK", Name: "Extinction", Role: SignalRoleStop, Indications: []SignalLightIndication{}}}}
	all := SignalAspect{ID: "ALL", Name: "Tous les feux", Role: SignalRoleOther, ManualOnly: true}
	for i := 0; i < MaxSignalLights; i++ {
		id := fmt.Sprintf("light-%d", i+1)
		p.Lights = append(p.Lights, SignalLightDefinition{ID: id, TargetID: "main", Color: "#FFFFFF", Position: &SignalLightPosition{X: float64(i % 3), Y: float64(i / 3)}})
		all.Indications = append(all.Indications, SignalLightIndication{LightID: id, State: SignalLightOn})
	}
	p.Aspects = append(p.Aspects, all)
	return p
}
