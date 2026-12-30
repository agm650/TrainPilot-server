package service

import (
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/observability"
)

type blockedLogSink struct {
	once    sync.Once
	entered chan struct{}
	release chan struct{}
}

func (s *blockedLogSink) Write(p []byte) (int, error) {
	s.once.Do(func() { close(s.entered) })
	<-s.release
	return len(p), nil
}

func TestSaturatedDiagnosticLogDoesNotDelayEmergencyStop(t *testing.T) {
	sink := &blockedLogSink{entered: make(chan struct{}), release: make(chan struct{})}
	log := observability.NewDiagnosticLog(sink, "json", slog.LevelInfo)
	defer func() {
		close(sink.release)
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := log.Close(ctx); err != nil {
			t.Error(err)
		}
	}()
	log.Logger.Info("first")
	select {
	case <-sink.entered:
	case <-time.After(time.Second):
		t.Fatal("sink did not block")
	}
	for i := 0; i < 1024; i++ {
		log.Logger.Info("queued")
	}
	c, _, sim, _, user, _ := newControlFixture(t)
	c.SetLogger(log.Logger)
	metrics := observability.New(":memory:")
	c.SetMetrics(metrics)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	started := time.Now()
	done := make(chan error, 1)
	go func() {
		if err := c.EmergencyStop(ctx, user); err != nil {
			done <- err
			return
		}
		done <- c.SetTrackPower(ctx, user, false)
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("STOP waited for the diagnostic sink")
	}
	if !sim.Snapshot().EmergencyStop || sim.Snapshot().TrackPower {
		t.Fatal("STOP/OFF was not transmitted")
	}
	t.Logf("STOP/OFF with blocked diagnostic sink: %v", time.Since(started))
	dropped, _ := log.Stats()
	if dropped == 0 {
		t.Fatal("saturated sink loss was not measured")
	}
}
