package service

import (
	"testing"
	"time"
)

func TestSignalDeliveryStateRetryRefreshAndResetWithoutIO(t *testing.T) {
	now := time.Unix(1000, 0)
	var delivery signalDeliveryState
	for _, want := range []time.Duration{250 * time.Millisecond, 500 * time.Millisecond, time.Second, 2 * time.Second, 2 * time.Second} {
		delivery.failed(now)
		if delivery.retryAt.Sub(now) != want || delivery.retryReady(delivery.retryAt.Add(-time.Nanosecond)) || !delivery.retryReady(delivery.retryAt) {
			t.Fatalf("retry delay=%s want=%s", delivery.retryAt.Sub(now), want)
		}
		now = now.Add(want)
	}
	delivery.sent(now)
	if !delivery.retryAt.IsZero() || delivery.retryDelay != 0 || !delivery.retryReady(now) {
		t.Fatal("success did not reset retry")
	}
	if delivery.refreshDue(now.Add(time.Hour), 0) || delivery.refreshDue(now.Add(50*time.Millisecond-time.Nanosecond), 50*time.Millisecond) || !delivery.refreshDue(now.Add(50*time.Millisecond), 50*time.Millisecond) {
		t.Fatal("refresh boundary changed")
	}
	delivery.failed(now)
	if delivery.retryDelay != 250*time.Millisecond {
		t.Fatal("retry did not restart from minimum")
	}
	delivery.resetRetry()
	if !delivery.lastSent.Equal(now) {
		t.Fatal("invalidation erased last successful write")
	}
}
