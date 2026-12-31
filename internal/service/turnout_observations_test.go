package service

import (
	"github.com/agm650/TrainPilot-server/internal/station"
	"testing"
	"time"
)

func TestTurnoutObservationsFenceSeedAndInvalidationWithoutIO(t *testing.T) {
	turnout := tripleTurnout()
	var observations turnoutObservations
	endpoint := turnout.Endpoints[0].ID
	now := time.Unix(1000, 0)
	fence := accessoryObservationFence{valid: true, startedAt: now, confirmation: 2}
	event := station.AccessoryStateEvent{Position: station.AccessoryPosition1, State: station.AccessoryReportKnown, Quality: station.AccessoryReportPhysical, ObservedAt: now.Add(-time.Nanosecond)}
	if !observations.observe(turnout.ID, endpoint, event, fence) {
		t.Fatal("valid report rejected")
	}
	if observations.confirmed(turnout.ID, map[string]bool{endpoint: true}, 2) {
		t.Fatal("old report confirmed current command")
	}
	event.ObservedAt = now
	if !observations.observe(turnout.ID, endpoint, event, fence) || !observations.confirmed(turnout.ID, map[string]bool{endpoint: true}, 2) {
		t.Fatal("current report did not confirm")
	}
	event.State = station.AccessoryReportUnknown
	event.Position = ""
	if !observations.observe(turnout.ID, endpoint, event, fence) {
		t.Fatal("unknown observation missing")
	}
	turnout.ReportedPosition = "straight"
	observations.seed(turnout)
	_, state, _ := observations.resolve(turnout)
	if state != station.AccessoryReportUnknown {
		t.Fatal("persisted seed replaced an unknown live report")
	}
	observations.invalidate(turnout.ID)
	if observations.confirmed(turnout.ID, map[string]bool{endpoint: true}, 2) {
		t.Fatal("invalidation retained confirmation")
	}
	observations.seed(turnout)
	_, state, _ = observations.resolve(turnout)
	if state != station.AccessoryReportKnown {
		t.Fatal("fresh seeding failed")
	}
}
