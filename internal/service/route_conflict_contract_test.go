package service

import (
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/model/routefixture"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/store"
	"testing"
)

func TestSignalRouteConflictUsesDomainContract(t *testing.T) {
	for _, tc := range routefixture.Conflicts() {
		t.Run(tc.Name, func(t *testing.T) {
			snapshot := store.SignalRoutingSnapshot{Definitions: map[string]model.RouteDefinition{tc.Candidate.ID: tc.Candidate, tc.Other.ID: tc.Other}, Routes: map[string]model.Route{tc.Candidate.ID: {State: "active"}}, Turnouts: map[string]model.Turnout{}}
			if tc.Other.ID != tc.Candidate.ID && tc.OtherState != "missing" {
				snapshot.Routes[tc.Other.ID] = model.Route{State: tc.OtherState}
			}
			for id, position := range tc.Candidate.TurnoutStates {
				snapshot.Turnouts[id] = model.Turnout{ID: id, DesiredPosition: position, ReportedPosition: position, ReportedStatus: station.AccessoryReportKnown, Quality: station.AccessoryReportStation, CommandStatus: model.TurnoutCommandSucceeded}
			}
			if got := signalRouteConflict(tc.Candidate, snapshot); got != tc.Want {
				t.Fatalf("rule conflict=%v want=%v", got, tc.Want)
			}
			selection := SelectSignalRoute(model.SignalDefinition{Routes: []model.SignalRouteBinding{{RouteID: tc.Candidate.ID}}}, snapshot)
			want := ""
			if tc.Want {
				want = "route_conflict"
			}
			if selection.Reason != want {
				t.Fatalf("selection reason=%s want=%s", selection.Reason, want)
			}
		})
	}
}
