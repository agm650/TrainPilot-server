// Package routefixture holds the shared Go/SQLite conflict contract cases.
package routefixture

import "github.com/agm650/TrainPilot-server/internal/model"

type ConflictCase struct {
	Name             string
	Candidate, Other model.RouteDefinition
	OtherState       string
	Want             bool
}

func Conflicts() []ConflictCase {
	var cases []ConflictCase
	for _, state := range []string{"idle", "reserved", "active", "missing", "unknown"} {
		for _, relation := range []string{"none", "direct", "inverse", "block", "turnout_same", "turnout_different", "self"} {
			a := model.RouteDefinition{ID: "a", Name: "A", BlockIDs: []string{"block-a"}, TurnoutStates: map[string]string{"turnout-a": "straight"}}
			b := model.RouteDefinition{ID: "b", Name: "B", BlockIDs: []string{"block-b"}, TurnoutStates: map[string]string{"turnout-b": "straight"}}
			switch relation {
			case "direct":
				a.ConflictRouteIDs = []string{b.ID}
			case "inverse":
				b.ConflictRouteIDs = []string{a.ID}
			case "block":
				b.BlockIDs = a.BlockIDs
			case "turnout_same":
				b.TurnoutStates = map[string]string{"turnout-a": "straight"}
			case "turnout_different":
				b.TurnoutStates = map[string]string{"turnout-a": "diverging"}
			case "self":
				b = a
			}
			cases = append(cases, ConflictCase{Name: relation + "/" + state, Candidate: a, Other: b, OtherState: state, Want: (state == "reserved" || state == "active") && relation != "none" && relation != "self"})
		}
	}
	return cases
}
