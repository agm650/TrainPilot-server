package dccex

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/station"
)

func TestTurnoutModeDefaultsAndInvalidConfiguration(t *testing.T) {
	d := NewTCP("unused", time.Second)
	t.Cleanup(func() { _ = d.Close() })
	if d.turnoutMode != station.AccessoryControlRaw || !d.Capabilities().AccessoryControl {
		t.Fatal("legacy constructor must preserve raw control")
	}
	for _, mode := range []station.AccessoryControlMode{"", "RAW", "other"} {
		if got, err := NewTCPWithTurnoutMode("unused", time.Second, mode); err == nil || got != nil {
			t.Fatalf("invalid mode %q accepted: %v", mode, err)
		}
	}
}

func TestDeclaredTurnoutsDoNotFallBackToRawControl(t *testing.T) {
	d, err := NewTCPWithTurnoutMode("unused", time.Second, station.AccessoryControlDeclared)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if d.Capabilities().AccessoryControl {
		t.Fatal("unprepared declared control must not be advertised")
	}
	err = d.SetBasicAccessory(context.Background(), station.AccessoryCommand{Address: 1, Position: station.AccessoryPosition1})
	if !errors.Is(err, station.ErrUnsupported) {
		t.Fatalf("unprepared declared command: %v", err)
	}
	select {
	case event := <-d.AccessoryStateEvents():
		t.Fatalf("unprepared command fabricated a report: %+v", event)
	default:
	}
}
