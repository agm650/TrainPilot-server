package service

import (
	"context"
	"errors"
	"time"

	"github.com/agm650/TrainPilot-server/internal/clock"
)

// SetClock configures business time before Start. It is separate from transport
// deadlines, observation fences, journals and performance measurements.
func (s *SignalService) SetClock(clk clock.Clock) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		return errors.New("configure signal clock before Start")
	}
	if _, ok := clk.(interface {
		WaitUntil(context.Context, time.Time) error
	}); !ok {
		return errors.New("signal clock must support cancellable WaitUntil")
	}
	s.clock = clk
	return nil
}

func (s *SignalService) businessNow() time.Time {
	if s.clock != nil {
		return s.clock.Now()
	}
	// Retain the monotonic component used by production duration comparisons.
	return time.Now()
}

func (s *SignalService) waitUntil(ctx context.Context, deadline time.Time) error {
	if s.clock != nil {
		return s.clock.(interface {
			WaitUntil(context.Context, time.Time) error
		}).WaitUntil(ctx, deadline)
	}
	return (clock.Real{}).WaitUntil(ctx, deadline)
}
