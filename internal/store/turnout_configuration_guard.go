package store

import (
	"context"
	"fmt"
	"time"
)

// Configuration is separate from the routing guard: a native confirmation may
// update runtime routing state without canceling its own configuration lease.
// Imports take configuration before routing. Neither lease holds a SQL tx.
func (s *Store) WithTurnoutConfiguration(ctx context.Context, use func(context.Context) error) error {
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
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.turnoutConfigurationLeaseMu.Lock()
	if s.turnoutConfigurationWriters > 0 {
		s.turnoutConfigurationLeaseMu.Unlock()
		return fmt.Errorf("%w: turnout configuration mutation pending", ErrConflict)
	}
	if s.turnoutConfigurationLeases == nil {
		s.turnoutConfigurationLeases = map[uint64]context.CancelFunc{}
	}
	s.turnoutConfigurationLeaseID++
	id := s.turnoutConfigurationLeaseID
	s.turnoutConfigurationLeases[id] = cancel
	s.turnoutConfigurationLeaseMu.Unlock()
	defer func() {
		s.turnoutConfigurationLeaseMu.Lock()
		delete(s.turnoutConfigurationLeases, id)
		s.turnoutConfigurationLeaseMu.Unlock()
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	return use(ctx)
}

func (s *Store) lockTurnoutConfigurationMutation() func() {
	s.turnoutConfigurationLeaseMu.Lock()
	s.turnoutConfigurationWriters++
	for _, cancel := range s.turnoutConfigurationLeases {
		cancel()
	}
	s.turnoutConfigurationLeaseMu.Unlock()
	s.turnoutConfigurationMu.Lock()
	return func() {
		s.turnoutConfigurationMu.Unlock()
		s.turnoutConfigurationLeaseMu.Lock()
		s.turnoutConfigurationWriters--
		s.turnoutConfigurationLeaseMu.Unlock()
	}
}
