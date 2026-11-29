package model

const SignalProfileSNCFTID3 = "SNCF_TID_3"

func SNCFTID3Profile() SignalProfile {
	return SignalProfile{ID: SignalProfileSNCFTID3, Name: "SNCF TID trois feux", RuleSetID: SignalRuleSetDirection3, FallbackAspect: "OFF",
		Targets: []SignalTarget{{ID: "direction", Name: "Indication de direction"}},
		Lights:  []SignalLightDefinition{{ID: "one", TargetID: "direction", Color: "#FFFFFF"}, {ID: "two", TargetID: "direction", Color: "#FFFFFF"}, {ID: "three", TargetID: "direction", Color: "#FFFFFF"}},
		Aspects: []SignalAspect{
			{ID: "OFF", Name: "Extinction", Role: SignalRoleStop, Indications: []SignalLightIndication{}},
			{ID: "D1", Name: "Direction 1", Role: SignalRoleOther, Indications: []SignalLightIndication{{LightID: "one", State: SignalLightOn}}},
			{ID: "D2", Name: "Direction 2", Role: SignalRoleOther, Indications: []SignalLightIndication{{LightID: "one", State: SignalLightOn}, {LightID: "two", State: SignalLightOn}}},
			{ID: "D3", Name: "Direction 3", Role: SignalRoleOther, Indications: []SignalLightIndication{{LightID: "one", State: SignalLightOn}, {LightID: "two", State: SignalLightOn}, {LightID: "three", State: SignalLightOn}}},
		}}
}
