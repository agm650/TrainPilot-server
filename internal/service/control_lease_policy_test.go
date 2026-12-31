package service

import (
	"github.com/agm650/TrainPilot-server/internal/model"
	"testing"
	"time"
)

func TestLeaseSweepPlannerBoundariesAndPendingStops(t *testing.T) {
	now := time.Unix(1000, 0)
	before, at, after := now.Add(-time.Nanosecond), now, now.Add(time.Nanosecond)
	for _, tc := range []struct {
		name     string
		lease    model.ControlLease
		recovery bool
		action   leaseSweepAction
		reason   string
	}{
		{name: "valid", lease: model.ControlLease{State: model.LeaseActive, ExpiresAt: after}},
		{name: "at expiry", lease: model.ControlLease{State: model.LeaseActive, ExpiresAt: at}, action: leaseSweepStop, reason: "heartbeat_timeout"},
		{name: "past expiry", lease: model.ControlLease{State: model.LeaseActive, ExpiresAt: before}, action: leaseSweepStop, reason: "heartbeat_timeout"},
		{name: "storage recovery", lease: model.ControlLease{State: model.LeaseActive, ExpiresAt: after}, recovery: true, action: leaseSweepStop, reason: "storage_unavailable"},
		{name: "missing stop", lease: model.ControlLease{State: model.LeaseStopping, ReleaseReason: "client_release"}, action: leaseSweepRetryStop, reason: "client_release"},
		{name: "grace not finished", lease: model.ControlLease{State: model.LeaseStopping, ReleaseAfter: &after}},
		{name: "grace exact", lease: model.ControlLease{State: model.LeaseStopping, ReleaseAfter: &at, ReleaseReason: "heartbeat_timeout"}, action: leaseSweepRelease, reason: "heartbeat_timeout"},
		{name: "grace past", lease: model.ControlLease{State: model.LeaseStopping, ReleaseAfter: &before}, action: leaseSweepRelease},
		{name: "released", lease: model.ControlLease{State: model.LeaseReleased}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			decision := (leaseSweepPlanner{now: now, storageRecovery: tc.recovery}).decide(tc.lease)
			if decision.action != tc.action || decision.reason != tc.reason {
				t.Fatalf("decision=%+v want=%d/%s", decision, tc.action, tc.reason)
			}
		})
	}
}
