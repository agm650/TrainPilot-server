package z21

import (
	"context"
	"github.com/agm650/TrainPilot-server/internal/station"
)

var _ station.BasicAccessoryStateQuerier = (*Driver)(nil)

func (d *Driver) QueryBasicAccessory(ctx context.Context, address int) (station.AccessoryStateEvent, error) {
	if err := ctx.Err(); err != nil {
		return station.AccessoryStateEvent{}, err
	}
	if err := station.CheckCommandAllowed(d); err != nil {
		return station.AccessoryStateEvent{}, err
	}
	return d.getAccessoryState(ctx, address)
}
