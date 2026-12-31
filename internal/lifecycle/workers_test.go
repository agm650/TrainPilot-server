package lifecycle

import (
	"context"
	"testing"
)

func TestWorkersTrackCancellationCompletionAndRepeatedClose(t *testing.T) {
	var workers Workers
	ctx, ok := workers.Begin(context.Background())
	if !ok {
		t.Fatal("begin failed")
	}
	entered, release := make(chan struct{}), make(chan struct{})
	if !workers.Go(func(ctx context.Context) { close(entered); <-ctx.Done(); <-release }) {
		t.Fatal("worker denied")
	}
	<-entered
	workers.Cancel()
	workers.Cancel()
	if ctx.Err() != context.Canceled || workers.Count() != 1 {
		t.Fatal("worker cancellation/completion confused")
	}
	wait, cancel := context.WithCancel(context.Background())
	cancel()
	if err := workers.Wait(wait); err != context.Canceled {
		t.Fatal(err)
	}
	close(release)
	if err := workers.Wait(context.Background()); err != nil || workers.Count() != 0 {
		t.Fatal(err)
	}
	if workers.Go(func(context.Context) { t.Error("worker admitted after cancellation") }) {
		t.Fatal("late worker admitted")
	}
	if _, ok := workers.Begin(context.Background()); ok {
		t.Fatal("closed group restarted")
	}
}
