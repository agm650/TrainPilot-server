package service

import (
	"github.com/agm650/TrainPilot-server/internal/model"
	"testing"
	"time"
)

func TestSignalOpeningStabilityAndImmediateRestriction(t *testing.T) {
	p := model.SNCFBAL3Profile()
	now := time.Unix(1000, 0)
	var f signalOpeningFilter
	apply := func(at time.Duration, current, target model.SignalAspectID, route string, want model.SignalAspectID, waiting bool) {
		t.Helper()
		got, wait := f.apply(now.Add(at), 500*time.Millisecond, p, current, target, route)
		if got != want || wait != waiting {
			t.Fatalf("at %s: %s/%v want %s/%v", at, got, wait, want, waiting)
		}
	}
	apply(0, "S", "A", "r1", "S", true)
	apply(499*time.Millisecond, "S", "A", "r1", "S", true)
	apply(500*time.Millisecond, "S", "A", "r1", "A", false)
	apply(501*time.Millisecond, "A", "VL", "r1", "A", true)
	apply(600*time.Millisecond, "A", "S", "r1", "S", false)
	apply(700*time.Millisecond, "S", "VL", "r1", "S", true)
	apply(1100*time.Millisecond, "S", "VL", "r2", "S", true) // New route restarts stability.
	apply(1599*time.Millisecond, "S", "VL", "r2", "S", true)
	apply(1600*time.Millisecond, "S", "VL", "r2", "VL", false)
	apply(1601*time.Millisecond, "VL", "A", "r2", "A", false)
	if got, wait := f.apply(now, 0, p, "S", "VL", ""); got != "VL" || wait {
		t.Fatal(got, wait)
	}
}

func TestSignalOpeningDelayConfigurationLifecycle(t *testing.T) {
	s, _, _, _ := automaticSignalFixture(t, false)
	if s.openingDelay != 500*time.Millisecond {
		t.Fatal(s.openingDelay)
	}
	if s.SetOpeningDelay(time.Second) == nil {
		t.Fatal("running configuration changed")
	}
	s.Close()
	if s.SetOpeningDelay(-time.Millisecond) == nil {
		t.Fatal("negative delay accepted")
	}
	if err := s.SetOpeningDelay(0); err != nil {
		t.Fatal(err)
	}
}
