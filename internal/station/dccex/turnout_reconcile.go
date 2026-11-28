package dccex

import (
	"context"
	"errors"
	"fmt"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station"
)

var ErrTurnoutObjectConflict = errors.New("DCC-EX turnout definition or ownership conflict")

func (d *Driver) ManagesDeclaredTurnouts() bool {
	return d.turnoutMode == station.AccessoryControlDeclared
}

func sameDesiredBinding(a, b model.DCCEXTurnoutBinding) bool {
	a.CreatedAddress, b.CreatedAddress = 0, 0
	return a == b
}

// PrepareTurnoutBinding compares metadata only. The caller must hold a current
// configuration lease for the whole operation and persist successful provenance.
// This never sends a position, deletion, EEPROM, power or locomotive command.
func (d *Driver) PrepareTurnoutBinding(ctx context.Context, b model.DCCEXTurnoutBinding) (bool, error) {
	d.mu.Lock()
	current, exists := d.turnoutBindings[b.LinearAddress]
	id := d.connectionID
	d.mu.Unlock()
	if !exists || !sameDesiredBinding(current.definition, b) {
		return false, ErrTurnoutBindingStale
	}
	object, err := d.ReadTurnoutObject(ctx, b.ObjectID)
	missing := errors.Is(err, ErrTurnoutObjectMissing)
	if err != nil && !missing {
		return false, err
	}
	changed := missing
	if !missing {
		if b.CreatedAddress == 0 || object.Kind != "DCC" || object.LinearAddress != b.CreatedAddress {
			return false, fmt.Errorf("%w: object %d must match its locally created DCC definition", ErrTurnoutObjectConflict, b.ObjectID)
		}
		changed = object.LinearAddress != b.LinearAddress
	}
	if changed {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		d.mu.Lock()
		current, exists = d.turnoutBindings[b.LinearAddress]
		valid := exists && sameDesiredBinding(current.definition, b) && id == d.connectionID && d.conn != nil
		if valid {
			current.initialized = false
			current.verified = false
			d.turnoutBindings[b.LinearAddress] = current
		}
		d.mu.Unlock()
		if !valid {
			return false, ErrTurnoutBindingStale
		}
		// All replies are drained through the targeted JT fence. An O alone is
		// insufficient, and any X prevents acquiring creation provenance.
		reply := d.queryTurnout(ctx, b.ObjectID, fmt.Sprintf("<T %d DCC %d>\n<T %d X>\n<JT %d>\n", b.ObjectID, b.LinearAddress, b.ObjectID, b.ObjectID))
		if reply.err != nil {
			return false, reply.err
		}
		object = reply.object
	}
	if object.Kind != "DCC" || object.LinearAddress != b.LinearAddress {
		return false, ErrTurnoutObjectConflict
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	current, exists = d.turnoutBindings[b.LinearAddress]
	if !exists || !sameDesiredBinding(current.definition, b) || id != d.connectionID || d.conn == nil {
		return false, ErrTurnoutBindingStale
	}
	current.verified = true
	current.definition.CreatedAddress = b.LinearAddress
	d.turnoutBindings[b.LinearAddress] = current
	return changed, nil
}
