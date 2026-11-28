package model_test

import (
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/model/turnoutfixture"
	"testing"
)

func TestTurnoutInitializationUniversalSafety(t *testing.T) {
	good := []model.TurnoutInitializationStep{{EndpointID: "A", Position: model.AccessoryPosition1}, {EndpointID: "B", Position: model.AccessoryPosition1, WaitAfterMS: 100}}
	for _, tc := range []struct {
		steps []model.TurnoutInitializationStep
		valid bool
	}{
		{good, true}, {[]model.TurnoutInitializationStep{{EndpointID: "A", Position: model.AccessoryPosition2}, {EndpointID: "B", Position: model.AccessoryPosition1}}, false},
		{good[:1], false}, {[]model.TurnoutInitializationStep{{EndpointID: "missing", Position: model.AccessoryPosition1}}, false},
	} {
		turnout := turnoutfixture.ThreeWay()
		turnout.InitializationSequence = tc.steps
		if err := model.ValidateTurnout(turnout); (err == nil) != tc.valid {
			t.Fatal(tc, err)
		}
	}
}
