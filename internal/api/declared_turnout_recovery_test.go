package api

import (
	"context"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/station"
)

func TestDeclaredPowerLossPublishesUnknownAndMasksPersistedTurnoutState(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	driver, send := newAPIDeclaredDCCEXPeer(t)
	httpServer, apiClient, token := newTurnoutDriverHTTPFixture(t, ctx, driver)
	ws := dialTestWebSocket(t, httpServer.URL, token)
	defer ws.close()
	readTestSnapshot(t, ws)
	before, err := apiClient.Turnouts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, turnout := range before {
		if turnout.ID == "triple" {
			found = true
			if turnout.ReportedStatus != station.AccessoryReportKnown || turnout.ReportedPosition != "straight" {
				t.Fatal(turnout)
			}
		}
	}
	if !found {
		t.Fatal("fixture turnout missing")
	}
	// A quick OFF/ON must not revive the values stored before the pulse.
	send("<p0 MAIN><p1 MAIN>")
	deadline := time.Now().Add(3 * time.Second)
	unknown := false
	for time.Now().Before(deadline) {
		items, err := apiClient.Turnouts(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, turnout := range items {
			if turnout.ID == "triple" && turnout.ReportedStatus == station.AccessoryReportUnknown && turnout.ReportedPosition == "" {
				unknown = true
			}
		}
		if unknown {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if !unknown {
		t.Fatal("REST revived persisted turnout state after power pulse")
	}
	announced := false
	for i := 0; i < 20 && !announced; i++ {
		var event struct {
			Type    string `json:"type"`
			Payload struct {
				TurnoutID        string                       `json:"turnoutId"`
				ReportedStatus   station.AccessoryReportState `json:"reportedStatus"`
				ReportedPosition string                       `json:"reportedPosition"`
			} `json:"payload"`
		}
		ws.readJSON(t, &event)
		announced = event.Type == "turnout.state.changed" && event.Payload.TurnoutID == "triple" && event.Payload.ReportedStatus == station.AccessoryReportUnknown && event.Payload.ReportedPosition == ""
	}
	if !announced {
		t.Fatal("connected clients were not told about unknown turnout state")
	}
	if err := apiClient.SetTurnout(ctx, "triple", "right"); err == nil {
		t.Fatal("ordinary command initialized an uncertain compound turnout")
	}
}
