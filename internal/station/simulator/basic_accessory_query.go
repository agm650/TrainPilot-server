package simulator

import (
	"context"
	"github.com/agm650/TrainPilot-server/internal/station"
)

var _ station.BasicAccessoryStateQuerier = (*Simulator)(nil)

func (s *Simulator) QueryBasicAccessory(ctx context.Context, address int) (station.AccessoryStateEvent, error) {
	if err := ctx.Err(); err != nil {
		return station.AccessoryStateEvent{}, err
	}
	if err := (station.AccessoryCommand{Address: address, Position: station.AccessoryPosition1}).Validate(); err != nil {
		return station.AccessoryStateEvent{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.state.Connected {
		return station.AccessoryStateEvent{}, station.ErrOffline
	}
	now := s.clock.Now()
	s.applyDueAccessoryReportsLocked(now)
	e := station.AccessoryStateEvent{Address: address, State: station.AccessoryReportUnknown, Quality: station.AccessoryReportPhysical, ObservedAt: now}
	value := s.state.Accessories[address]
	if value.Reported.Valid() && !value.Pending {
		e.Position = value.Reported
		e.State = station.AccessoryReportKnown
	}
	return e, nil
}
