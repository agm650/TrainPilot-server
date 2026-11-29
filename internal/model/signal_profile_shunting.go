package model

const SignalProfileSNCFManoeuvre2 = "SNCF_MANOEUVRE_2"

func SNCFManoeuvre2Profile() SignalProfile {
	return SignalProfile{ID: SignalProfileSNCFManoeuvre2, Name: "SNCF manœuvre deux feux", RuleSetID: SignalRuleSetShunting2, FallbackAspect: "Cv",
		Targets: []SignalTarget{{ID: "main", Name: "Cible de manœuvre"}},
		Lights:  []SignalLightDefinition{{ID: "violet", TargetID: "main", Color: "#8000FF"}, {ID: "white", TargetID: "main", Color: "#FFFFFF"}},
		Aspects: []SignalAspect{
			{ID: "Cv", Name: "Carré violet", Role: SignalRoleStop, Indications: []SignalLightIndication{{LightID: "violet", State: SignalLightOn}}},
			{ID: "M", Name: "Manœuvre", Role: SignalRoleProceed, Indications: []SignalLightIndication{{LightID: "white", State: SignalLightOn}}},
		}}
}
