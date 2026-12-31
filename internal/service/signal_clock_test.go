package service

import (
	"context"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/model"
)

// Events are the synchronization barrier; the timer only bounds a stuck test.
func awaitSignalEvent(t *testing.T, s *SignalService, changes <-chan events.Event, condition func(model.SignalState) bool) model.SignalState {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		state, err := s.State("s1")
		if err == nil && condition(state) {
			return state
		}
		select {
		case <-changes:
		case <-ctx.Done():
			t.Fatalf("signal barrier: %+v, err=%v", state, err)
		}
	}
}

func TestSignalClockOpeningAndImmediateRestriction(t *testing.T) {
	clk := clock.NewFake(time.Unix(1000, 0))
	s, occupancy, _, _ := automaticSignalFixture(t, false, clk)
	if s.SetClock(clk) == nil {
		t.Fatal("running clock changed")
	}
	observeAutomaticBlocks(t, occupancy, 1, model.OccupancyFree, model.OccupancyFree, model.OccupancyFree)
	s.reconcile()
	assertDesired := func(want model.SignalAspectID) {
		t.Helper()
		state, err := s.State("c")
		if err != nil || state.DesiredAspect != want {
			t.Fatalf("desired=%s want=%s err=%v", state.DesiredAspect, want, err)
		}
	}
	assertDesired("S")
	clk.Advance(499 * time.Millisecond)
	s.reconcile()
	assertDesired("S")
	clk.Advance(time.Millisecond)
	s.reconcile()
	assertDesired("A")
	observeAutomaticBlocks(t, occupancy, 2, model.OccupancyFree, model.OccupancyFree, model.OccupancyOccupied)
	s.reconcile()
	assertDesired("S")
}

func TestSignalClockRetryBackoffAndResync(t *testing.T) {
	clk := clock.NewFake(time.Unix(1000, 0))
	s := NewSignalService(nil, nil, nil, nil)
	if err := s.SetClock(clk); err != nil {
		t.Fatal(err)
	}
	r := &signalRuntime{}
	for _, want := range []time.Duration{250 * time.Millisecond, 500 * time.Millisecond, time.Second, 2 * time.Second, 2 * time.Second} {
		s.scheduleRetryLocked(r)
		if got := r.delivery.retryAt.Sub(clk.Now()); got != want {
			t.Fatalf("backoff=%s want=%s", got, want)
		}
		clk.Advance(want)
	}
	s.lastResyncWrite = clk.Now()
	done := make(chan error, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	go func() { done <- s.waitSignalResync(&signalJob{ctx: ctx, resync: true}) }()
	clk.Advance(49 * time.Millisecond)
	select {
	case err := <-done:
		t.Fatalf("resync before deadline: %v", err)
	default:
	}
	clk.Advance(time.Millisecond)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("resync did not finish at deadline")
	}
	s.lastResyncWrite = clk.Now()
	cancel()
	if err := s.waitSignalResync(&signalJob{ctx: ctx, resync: true}); err != context.Canceled {
		t.Fatal(err)
	}
	if err := s.waitSignalResync(&signalJob{ctx: ctx, resync: true, restrictive: true}); err != nil {
		t.Fatal("STOP delayed", err)
	}
}
