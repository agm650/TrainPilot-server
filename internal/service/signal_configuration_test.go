package service

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/station/simulator"
)

type retiringSignalDriver struct {
	*simulator.Simulator
	armed   atomic.Bool
	entered chan struct{}
}

func (d *retiringSignalDriver) SetExtendedAccessory(ctx context.Context, c station.ExtendedAccessoryCommand) error {
	if d.armed.CompareAndSwap(true, false) {
		close(d.entered)
		<-ctx.Done()
		return ctx.Err()
	}
	return d.Simulator.SetExtendedAccessory(ctx, c)
}

func TestSignalConfigurationRetirementIsPreemptibleByPowerOff(t *testing.T) {
	db, sim, bus := signalServiceFixture(t)
	o := signalOccupancyFixture(t, db, bus)
	signalObserveBlock(t, o, model.OccupancyFree, 1)
	if err := sim.SetTrackPower(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	d := &retiringSignalDriver{Simulator: sim, entered: make(chan struct{})}
	s := NewSignalService(db, d, bus, o)
	control := NewControlService(db, d, bus, clock.Real{}, time.Minute, time.Second, time.Second)
	control.SetSignalService(s)
	if err := s.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	awaitSignal(t, s, func(v model.SignalState) bool { return v.CommandedAspect != nil && !v.Pending })
	d.armed.Store(true)
	result := make(chan error, 1)
	var applied atomic.Bool
	go func() {
		result <- s.ApplySignalConfiguration(context.Background(), "s1", nil, func() error { applied.Store(true); return nil })
	}()
	select {
	case <-d.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("retirement did not reach transport")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := control.SetTrackPower(ctx, signalDispatcher, false); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if !errors.Is(err, ErrSignalUnavailable) {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("configuration stop blocked power-off")
	}
	if applied.Load() {
		t.Fatal("configuration committed after preempted stop")
	}
}
