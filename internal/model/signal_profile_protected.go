package model

const SignalProfileSNCFBAL4 = "SNCF_BAL_4"

func SNCFBAL4Profile() SignalProfile {
	p := SNCFBAL3Profile()
	p.ID, p.Name, p.RuleSetID, p.FallbackAspect = SignalProfileSNCFBAL4, "SNCF BAL avec carré", SignalRuleSetProtectedBAL4, "C"
	p.Lights = append(p.Lights, SignalLightDefinition{ID: "red-second", TargetID: "main", Color: "#FF0000"})
	p.Aspects = append([]SignalAspect{{ID: "C", Name: "Carré", Role: SignalRoleStop, Indications: []SignalLightIndication{{LightID: "red", State: SignalLightOn}, {LightID: "red-second", State: SignalLightOn}}}}, p.Aspects...)
	return p
}
