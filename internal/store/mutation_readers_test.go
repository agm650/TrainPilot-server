package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestMutationReadersCancelFenceAndIdempotentRelease(t *testing.T) {
	var routing, configuration mutationReaders
	ctx, release, ok := routing.admit(context.Background())
	if !ok {
		t.Fatal("reader denied")
	}
	defer release()
	configCtx, configRelease, ok := configuration.admit(context.Background())
	if !ok {
		t.Fatal("configuration reader denied")
	}
	defer configRelease()
	first, second := routing.announceWriter(), routing.announceWriter()
	defer first()
	defer second()
	if ctx.Err() != context.Canceled || configCtx.Err() != nil {
		t.Fatal("domain cancellation was not isolated")
	}
	_, _, ok = routing.admit(context.Background())
	if ok {
		t.Fatal("reader admitted with pending writers")
	}
	first()
	first()
	_, _, ok = routing.admit(context.Background())
	if ok {
		t.Fatal("second writer lost")
	}
	second()
	second()
	release()
	release()
	routing.mu.Lock()
	readers, writers := len(routing.readers), routing.writers
	routing.mu.Unlock()
	if readers != 0 || writers != 0 {
		t.Fatalf("readers=%d writers=%d", readers, writers)
	}
	_, release, ok = routing.admit(context.Background())
	if !ok {
		t.Fatal("reader not readmitted")
	}
	release()
}

func TestMutationGuardsReleaseOnErrorAndKeepIndependentDomains(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	injected := errors.New("fixture callback failure")
	if err := s.WithTurnoutConfiguration(context.Background(), func(context.Context) error { return injected }); !errors.Is(err, injected) {
		t.Fatal(err)
	}
	if err := s.WithSignalRoutingSnapshot(context.Background(), func(context.Context, SignalRoutingSnapshot) error { return injected }); !errors.Is(err, injected) {
		t.Fatal(err)
	}
	// A routing update during a native configuration lease must not cancel it.
	if err := s.WithTurnoutConfiguration(context.Background(), func(ctx context.Context) error {
		release := s.lockSignalRoutingMutation()
		release()
		release()
		return ctx.Err()
	}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	called := false
	if err := s.WithSignalRoutingSnapshot(ctx, func(context.Context, SignalRoutingSnapshot) error { called = true; return nil }); !errors.Is(err, context.Canceled) || called {
		t.Fatalf("cancelled routing admission: called=%v err=%v", called, err)
	}
}

func TestConfigurationGuardContendedReadCanCancel(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	release := s.lockTurnoutConfigurationMutation()
	defer release()
	ctx, cancel := context.WithCancel(context.Background())
	entered, done := make(chan struct{}), make(chan error, 1)
	go func() {
		close(entered)
		done <- s.WithTurnoutConfiguration(ctx, func(context.Context) error { t.Error("contended reader admitted"); return nil })
	}()
	<-entered
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("configuration read did not cancel")
	}
	release()
	release()
}
