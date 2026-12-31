// Package coordination fences application mutations against transport writes.
// It owns no database, station, clock or application service.
package coordination

import (
	"context"
	"errors"
	"sync"
)

type Coordinator struct {
	routingMu                   sync.RWMutex
	routingReaders              mutationReaders
	turnoutConfigurationMu      sync.RWMutex
	turnoutConfigurationReaders mutationReaders
}

func New() *Coordinator { return &Coordinator{} }

func (s *Coordinator) ReadRouting(use func() error) error {
	s.routingMu.RLock()
	defer s.routingMu.RUnlock()
	return use()
}

// The read lease spans final validation and an opening transport write. The
// caller completes any database transaction before entering transport code.
func (s *Coordinator) WithRouting(ctx context.Context, use func(context.Context) error) error {
	s.routingMu.RLock()
	defer s.routingMu.RUnlock()
	ctx, release, admitted := s.routingReaders.admit(ctx)
	if !admitted {
		return errors.New("signal routing mutation pending")
	}
	defer release()
	if err := ctx.Err(); err != nil {
		return err
	}
	return use(ctx)
}

func (s *Coordinator) LockRoutingMutation() func() {
	finish := s.routingReaders.announceWriter()
	s.routingMu.Lock()
	var once sync.Once
	return func() { once.Do(func() { s.routingMu.Unlock(); finish() }) }
}

func (s *Coordinator) MutateRouting(use func() error) error {
	release := s.LockRoutingMutation()
	defer release()
	return use()
}

func (s *Coordinator) MutateLayout(dryRun bool, use func() error) error {
	if !dryRun {
		release := s.LockTurnoutConfigurationMutation()
		defer release()
	}
	return s.MutateRouting(use)
}
