package model

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/station"
)

func TestTypedEventPayloadsPreserveHistoricalJSON(t *testing.T) {
	empty, user := "", "u1"
	stamp := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name    string
		payload any
		json    string
	}{
		{"power observed false", TrackPowerChanged{Enabled: false}, `{"enabled":false}`},
		{"power command empty actor", TrackPowerChanged{UserID: &empty}, `{"enabled":false,"userId":""}`},
		{"power command", TrackPowerChanged{Enabled: true, UserID: &user}, `{"enabled":true,"userId":"u1"}`},
		{"emergency observed false", TrackEmergencyStop{}, `{"active":false}`},
		{"emergency automatic", TrackEmergencyStop{Active: true}, `{"active":true}`},
		{"emergency user", TrackEmergencyStop{Active: true, UserID: &user}, `{"active":true,"userId":"u1"}`},
		{"emergency reset empty actor", TrackEmergencyStop{UserID: &empty}, `{"active":false,"userId":""}`},
		{"station null timestamp", StationStatusChanged{Connectivity: station.Offline}, `{"connectivity":"offline","lastSeen":null}`},
		{"station timestamp", StationStatusChanged{Connectivity: station.Online, LastSeen: &stamp}, `{"connectivity":"online","lastSeen":"2026-12-31T12:00:00Z"}`},
		{"route reserved empty session", RouteReserved{RouteID: "r"}, `{"routeId":"r","sessionId":""}`},
		{"route activated or released", RouteChanged{RouteID: "r"}, `{"routeId":"r"}`},
		{"turnout commanded", TurnoutCommanded{TurnoutID: "t", TargetPosition: "left"}, `{"turnoutId":"t","targetPosition":"left"}`},
		{"turnout failed", TurnoutCommandFailedEvent{TurnoutID: "t", TargetPosition: "left", Reason: "driver_error"}, `{"turnoutId":"t","targetPosition":"left","reason":"driver_error"}`},
		{"turnout unknown", TurnoutStateChanged{TurnoutID: "t", ReportedStatus: station.AccessoryReportUnknown, CommandStatus: TurnoutCommandIdle}, `{"turnoutId":"t","desiredPosition":"","reportedPosition":"","reportedStatus":"unknown","pending":false,"commandStatus":"idle"}`},
		{"turnout confirmed", TurnoutStateChanged{TurnoutID: "t", DesiredPosition: "left", ReportedPosition: "left", ReportedStatus: station.AccessoryReportKnown, CommandStatus: TurnoutCommandSucceeded, ReportQuality: station.AccessoryReportAssumed}, `{"turnoutId":"t","desiredPosition":"left","reportedPosition":"left","reportedStatus":"known","pending":false,"commandStatus":"succeeded","reportQuality":"assumed"}`},
		{"speed zero", LocomotiveSpeedChanged{LocomotiveID: "l", Direction: station.Forward}, `{"locomotiveId":"l","speed":0,"direction":"forward","userId":""}`},
		{"function zero off", LocomotiveFunctionChanged{LocomotiveID: "l"}, `{"locomotiveId":"l","function":0,"enabled":false}`},
		{"lease expires", LocomotiveControlExpired{LeaseID: "lease", LocomotiveID: "l", Reason: "heartbeat_timeout", ReleaseAfter: stamp}, `{"leaseId":"lease","locomotiveId":"l","reason":"heartbeat_timeout","releaseAfter":"2026-12-31T12:00:00Z"}`},
		{"locomotive deletion", LocomotiveDeleted{LocomotiveID: "l"}, `{"locomotiveId":"l"}`},
		{"presentation revision", LayoutPresentationChanged{Revision: "revision"}, `{"revision":"revision"}`},
		{"empty rolling stock", RollingStockImported{}, `{"count":0,"replace":false,"userId":""}`},
		{"empty layout", LayoutImported{}, `{"blocks":0,"turnouts":0,"routes":0,"replace":false,"userId":""}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := json.Marshal(tc.payload)
			if err != nil {
				t.Fatal(err)
			}
			var got, want any
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(tc.json), &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got %s; want %s", data, tc.json)
			}
		})
	}
}
