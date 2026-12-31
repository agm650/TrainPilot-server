package service

import (
	"github.com/agm650/TrainPilot-server/internal/station"
	"testing"
)

func TestAccessoryEndpointStatePreservesPresenceReportAndMinimumQuality(t *testing.T) {
	turnout := tripleTurnout()
	for _, tc := range []struct {
		name     string
		states   map[string]accessoryEndpointState
		position string
		report   station.AccessoryReportState
		quality  station.AccessoryReportQuality
	}{
		{name: "absent", report: station.AccessoryReportUnknown, quality: station.AccessoryReportAssumed},
		{name: "unknown", states: map[string]accessoryEndpointState{turnout.Endpoints[0].ID: {report: station.AccessoryReportUnknown, quality: station.AccessoryReportStation}}, report: station.AccessoryReportUnknown, quality: station.AccessoryReportStation},
		{name: "invalid", states: map[string]accessoryEndpointState{turnout.Endpoints[0].ID: {report: station.AccessoryReportInvalid, quality: station.AccessoryReportPhysical}}, report: station.AccessoryReportInvalid, quality: station.AccessoryReportPhysical},
		{name: "partial", states: map[string]accessoryEndpointState{turnout.Endpoints[0].ID: {position: station.AccessoryPosition1, report: station.AccessoryReportKnown, quality: station.AccessoryReportPhysical}}, report: station.AccessoryReportUnknown, quality: station.AccessoryReportAssumed},
		{name: "known minimum quality", states: map[string]accessoryEndpointState{turnout.Endpoints[0].ID: {position: station.AccessoryPosition1, report: station.AccessoryReportKnown, quality: station.AccessoryReportPhysical}, turnout.Endpoints[1].ID: {position: station.AccessoryPosition1, report: station.AccessoryReportKnown, quality: station.AccessoryReportStation}}, position: "straight", report: station.AccessoryReportKnown, quality: station.AccessoryReportStation},
		{name: "forbidden vector", states: map[string]accessoryEndpointState{turnout.Endpoints[0].ID: {position: station.AccessoryPosition2, report: station.AccessoryReportKnown, quality: station.AccessoryReportAssumed}, turnout.Endpoints[1].ID: {position: station.AccessoryPosition2, report: station.AccessoryReportKnown, quality: station.AccessoryReportStation}}, report: station.AccessoryReportInvalid, quality: station.AccessoryReportAssumed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &RailwayService{accessoryEndpoints: map[string]map[string]accessoryEndpointState{turnout.ID: tc.states}}
			position, report, quality := r.resolveTurnoutObservationLocked(turnout)
			if position != tc.position || report != tc.report || quality != tc.quality {
				t.Fatalf("position=%s report=%s quality=%s want=%s/%s/%s", position, report, quality, tc.position, tc.report, tc.quality)
			}
		})
	}
}
