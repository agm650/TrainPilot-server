// Package maintenance owns retention intentions; persistence stays in adapters.
package maintenance

import (
	"context"
	"errors"
	"time"

	"github.com/agm650/TrainPilot-server/internal/coordination"
)

var ErrInvalidRequest = errors.New("invalid maintenance request")

const BatchBudget = 50 * time.Millisecond

type BatchRequest struct {
	Before              time.Time
	AfterID             string
	Limit               int
	DryRun              bool
	ProtectedSessionIDs []string
	// Dry-run projections only: selected histories would be removed first.
	ProjectAuditBefore *time.Time
	ProjectLeaseBefore *time.Time
}
type BatchResult struct {
	Scanned    int    `json:"scanned"`
	Candidates int    `json:"candidates"`
	Deleted    int    `json:"deleted"`
	Protected  int    `json:"protected"`
	Uncertain  bool   `json:"uncertain,omitempty"`
	AfterID    string `json:"-"`
	Done       bool   `json:"-"`
}

func (r BatchRequest) Validate() error {
	if r.Before.IsZero() || r.Limit < 1 || r.Limit > 1000 {
		return ErrInvalidRequest
	}
	return nil
}

type SessionRepository interface {
	PurgeSessionBatch(context.Context, BatchRequest) (BatchResult, error)
}
type SessionPurger struct {
	repository SessionRepository
	references *coordination.SessionReferences
}

func NewSessionPurger(repository SessionRepository, references *coordination.SessionReferences) *SessionPurger {
	return &SessionPurger{repository, references}
}
func (p *SessionPurger) Batch(ctx context.Context, request BatchRequest) (result BatchResult, err error) {
	ctx, cancel := context.WithTimeout(ctx, BatchBudget)
	defer cancel()
	if err = request.Validate(); err != nil {
		return result, err
	}
	err = p.references.WithSnapshot(ctx, func(ids []string) error {
		request.ProtectedSessionIDs = ids
		var e error
		result, e = p.repository.PurgeSessionBatch(ctx, request)
		return e
	})
	return
}
