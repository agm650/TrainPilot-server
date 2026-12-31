package model_test

import (
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/model/routefixture"
	"testing"
)

func TestRouteConflictContract(t *testing.T) {
	for _, tc := range routefixture.Conflicts() {
		t.Run(tc.Name, func(t *testing.T) {
			definitions := map[string]model.RouteDefinition{tc.Candidate.ID: tc.Candidate, tc.Other.ID: tc.Other}
			states := map[string]model.Route{tc.Other.ID: {ID: tc.Other.ID, State: tc.OtherState}}
			if tc.OtherState == "missing" {
				delete(states, tc.Other.ID)
			}
			if got := model.HasRouteConflict(tc.Candidate, definitions, states); got != tc.Want {
				t.Fatalf("conflict=%v want=%v", got, tc.Want)
			}
		})
	}
}
