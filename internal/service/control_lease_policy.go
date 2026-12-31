package service

import (
	"github.com/agm650/TrainPilot-server/internal/model"
	"time"
)

type leaseSweepAction uint8

const (
	leaseSweepWait leaseSweepAction = iota
	leaseSweepStop
	leaseSweepRetryStop
	leaseSweepRelease
)

type leaseSweepDecision struct {
	action leaseSweepAction
	reason string
}

// leaseSweepPlanner owns the immutable decision context of one inventory pass.
// Store mutations still recheck ownership, deadline and stop obligations
// atomically. The planner neither sends commands nor authorizes a release.
type leaseSweepPlanner struct {
	now             time.Time
	storageRecovery bool
}

func (p leaseSweepPlanner) decide(lease model.ControlLease) leaseSweepDecision {
	if lease.State == model.LeaseActive {
		if p.storageRecovery {
			return leaseSweepDecision{leaseSweepStop, "storage_unavailable"}
		}
		if !lease.ExpiresAt.After(p.now) {
			return leaseSweepDecision{leaseSweepStop, "heartbeat_timeout"}
		}
		return leaseSweepDecision{}
	}
	if lease.State != model.LeaseStopping {
		return leaseSweepDecision{}
	}
	if lease.ReleaseAfter == nil {
		return leaseSweepDecision{leaseSweepRetryStop, lease.ReleaseReason}
	}
	if lease.ReleaseAfter.After(p.now) {
		return leaseSweepDecision{}
	}
	return leaseSweepDecision{leaseSweepRelease, lease.ReleaseReason}
}
