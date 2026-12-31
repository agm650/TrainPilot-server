package coordination

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/agm650/TrainPilot-server/internal/domain"
)

// Configuration is separate from the routing guard: a native confirmation may
// update runtime routing state without canceling its own configuration lease.
// Imports take configuration before routing. Neither lease holds a SQL tx.
func (s *Coordinator) WithTurnoutConfiguration(ctx context.Context, use func(context.Context) error) error {
	if !s.turnoutConfigurationMu.TryRLock() {
		ticker := time.NewTicker(time.Millisecond)
		defer ticker.Stop()
		for !s.turnoutConfigurationMu.TryRLock() {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-ticker.C:
			}
		}
	}
	defer s.turnoutConfigurationMu.RUnlock()
	ctx, release, admitted := s.turnoutConfigurationReaders.admit(ctx)
	if !admitted {
		return fmt.Errorf("%w: turnout configuration mutation pending", domain.ErrConflict)
	}
	defer release()
	if err := ctx.Err(); err != nil {
		return err
	}
	return use(ctx)
}

func (s *Coordinator) LockTurnoutConfigurationMutation() func() {
	finish := s.turnoutConfigurationReaders.announceWriter()
	s.turnoutConfigurationMu.Lock()
	var once sync.Once
	return func() { once.Do(func() { s.turnoutConfigurationMu.Unlock(); finish() }) }
}
