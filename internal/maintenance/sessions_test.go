package maintenance

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/coordination"
)

type sessionRepositoryFunc func(context.Context, BatchRequest) (BatchResult, error)

func (f sessionRepositoryFunc) PurgeSessionBatch(ctx context.Context, r BatchRequest) (BatchResult, error) {
	return f(ctx, r)
}

func TestSessionPurgerPinsAndBudget(t *testing.T) {
	refs := coordination.NewSessionReferences()
	release := refs.Pin("active-request")
	defer release()
	called := false
	p := NewSessionPurger(sessionRepositoryFunc(func(ctx context.Context, r BatchRequest) (BatchResult, error) {
		called = true
		if len(r.ProtectedSessionIDs) != 1 || r.ProtectedSessionIDs[0] != "active-request" {
			t.Fatal(r.ProtectedSessionIDs)
		}
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > BatchBudget {
			t.Fatal("missing batch deadline")
		}
		<-ctx.Done()
		return BatchResult{}, ctx.Err()
	}), refs)
	_, err := p.Batch(context.Background(), BatchRequest{Before: time.Now(), Limit: 100})
	if !called || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(called, err)
	}
	// An aborted batch must release the admission guard.
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	done, err := refs.BeginAuthentication(ctx)
	if err != nil {
		t.Fatal(err)
	}
	done()
}
