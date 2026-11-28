package dccex

import (
	"context"
	"fmt"
	"time"

	"github.com/agm650/TrainPilot-server/internal/station"
)

func (d *Driver) InitializeBasicAccessory(ctx context.Context, command station.AccessoryCommand) error {
	if err := command.Validate(); err != nil {
		return err
	}
	if !d.ManagesDeclaredTurnouts() {
		return station.ErrUnsupported
	}
	return d.setDeclaredAccessory(ctx, command, true)
}

func (d *Driver) setDeclaredAccessory(ctx context.Context, command station.AccessoryCommand, initialize bool) (err error) {
	d.mu.Lock()
	b, exists := d.turnoutBindings[command.Address]
	connectionID, power, bindingGeneration := d.connectionID, d.feedbackPowerGeneration, d.turnoutBindingGeneration
	d.mu.Unlock()
	attempted := false
	defer func() {
		if err == nil || !attempted {
			return
		}
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.turnoutBindingGeneration == bindingGeneration {
			d.publishAccessoryState(station.AccessoryStateEvent{Address: command.Address, State: station.AccessoryReportUnknown, Quality: station.AccessoryReportStation, ObservedAt: time.Now(), Generation: d.feedbackGeneration, PowerGeneration: d.feedbackPowerGeneration, BindingGeneration: d.turnoutBindingGeneration})
		}
	}()
	if !exists || !b.verified {
		return fmt.Errorf("%w: DCC-EX turnout object is not prepared", station.ErrUnsupported)
	}
	if !initialize && !b.initialized {
		return station.ErrAccessoryInitializationRequired
	}
	value := 0
	if command.Position == station.AccessoryPosition2 {
		value = 1
	}
	preflight := func() error {
		d.mu.Lock()
		defer d.mu.Unlock()
		current, ok := d.turnoutBindings[command.Address]
		if !ok || !current.verified || !sameDesiredBinding(current.definition, b.definition) || d.connectionID != connectionID || d.feedbackPowerGeneration != power || d.turnoutBindingGeneration != bindingGeneration {
			return ErrTurnoutBindingStale
		}
		if !initialize && !current.initialized {
			return station.ErrAccessoryInitializationRequired
		}
		if d.trackPower != "on" {
			return fmt.Errorf("%w: DCC-EX MAIN track power must be on", station.ErrOffline)
		}
		current.initialized = false
		current.observationGeneration++
		d.turnoutBindings[command.Address] = current
		attempted = true
		return nil
	}
	reply := d.queryTurnoutWithCheck(ctx, b.definition.ObjectID, fmt.Sprintf("<T %d %d>\n<T %d X>\n<JT %d>\n", b.definition.ObjectID, value, b.definition.ObjectID, b.definition.ObjectID), preflight)
	if reply.err != nil {
		return reply.err
	}
	if reply.object.Kind != "DCC" || reply.object.LinearAddress != command.Address || reply.object.Position != command.Position {
		return fmt.Errorf("%w: turnout readback did not confirm the command", ErrTurnoutProtocol)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	current, ok := d.turnoutBindings[command.Address]
	if !ok || !sameDesiredBinding(current.definition, b.definition) || d.connectionID != connectionID || d.feedbackPowerGeneration != power || d.turnoutBindingGeneration != bindingGeneration || d.conn == nil || d.trackPower != "on" {
		return ErrTurnoutBindingStale
	}
	current.initialized = true
	current.position = reply.object.Position
	current.observationGeneration++
	d.turnoutBindings[command.Address] = current
	d.publishDeclaredTurnoutChangeLocked(b.definition.ObjectID, reply.object.Position)
	return nil
}

func (d *Driver) publishDeclaredTurnoutChangeLocked(objectID int, position station.AccessoryPosition) {
	if d.turnoutMode != station.AccessoryControlDeclared || d.conn == nil || d.trackPower != "on" || !position.Valid() {
		return
	}
	for address, b := range d.turnoutBindings {
		if b.definition.ObjectID == objectID && b.verified && b.initialized {
			if b.position != position {
				b.position = position
				b.observationGeneration++
				d.turnoutBindings[address] = b
			}
			d.publishAccessoryState(station.AccessoryStateEvent{Address: address, Position: position, State: station.AccessoryReportKnown, Quality: station.AccessoryReportStation, ObservedAt: time.Now(), Generation: d.feedbackGeneration, PowerGeneration: d.feedbackPowerGeneration, BindingGeneration: d.turnoutBindingGeneration, ObservationGeneration: b.observationGeneration})
			return
		}
	}
}

func (d *Driver) AccessoryStateEventCurrent(event station.AccessoryStateEvent) bool {
	if d.turnoutMode == station.AccessoryControlRaw {
		return true
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if event.InvalidateAll {
		return !d.closed && event.Generation == d.feedbackGeneration && event.PowerGeneration == d.feedbackPowerGeneration && event.BindingGeneration == d.turnoutBindingGeneration
	}
	b, ok := d.turnoutBindings[event.Address]
	current := ok && !d.closed && event.Generation == d.feedbackGeneration && event.PowerGeneration == d.feedbackPowerGeneration && event.BindingGeneration == d.turnoutBindingGeneration
	if event.State == station.AccessoryReportUnknown {
		return current
	}
	return current && d.conn != nil && d.firmware == verifiedTurnoutFirmware && d.trackPower == "on" && b.verified && b.initialized && event.ObservationGeneration == b.observationGeneration
}

func (d *Driver) BasicAccessorySynchronization(address int) station.AccessorySynchronization {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.turnoutMode != station.AccessoryControlDeclared {
		return station.AccessorySynchronization{}
	}
	b, exists := d.turnoutBindings[address]
	state := station.AccessorySynchronization{Managed: true, Prepared: exists && b.verified, Generation: d.feedbackGeneration, PowerGeneration: d.feedbackPowerGeneration, BindingGeneration: d.turnoutBindingGeneration, ObservationGeneration: b.observationGeneration}
	state.TurnoutID, state.EndpointID = b.definition.TurnoutID, b.definition.EndpointID
	state.Ready = state.Prepared && b.initialized && b.position.Valid() && !d.closed && d.conn != nil && d.health.Health().Connectivity == station.Online && d.firmware == verifiedTurnoutFirmware && d.trackPower == "on"
	if state.Ready {
		state.Position = b.position
	}
	return state
}

func (d *Driver) InvalidateBasicAccessory(address int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	b, ok := d.turnoutBindings[address]
	if !ok {
		return
	}
	b.initialized = false
	b.observationGeneration++
	d.turnoutBindings[address] = b
	d.publishAccessoryState(station.AccessoryStateEvent{Address: address, State: station.AccessoryReportUnknown, Quality: station.AccessoryReportStation, ObservedAt: time.Now(), Generation: d.feedbackGeneration, PowerGeneration: d.feedbackPowerGeneration, BindingGeneration: d.turnoutBindingGeneration})
}

func (d *Driver) publishTurnoutInvalidationLocked() {
	if d.turnoutMode != station.AccessoryControlDeclared || len(d.turnoutBindings) == 0 {
		return
	}
	d.publishAccessoryState(station.AccessoryStateEvent{InvalidateAll: true, State: station.AccessoryReportUnknown, Quality: station.AccessoryReportStation, ObservedAt: time.Now(), Generation: d.feedbackGeneration, PowerGeneration: d.feedbackPowerGeneration, BindingGeneration: d.turnoutBindingGeneration})
}

func (d *Driver) DeclaredTurnoutFirmware() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.firmware
}
