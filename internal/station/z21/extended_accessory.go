package z21

import (
	"context"
	"net"
	"time"

	"github.com/agm650/TrainPilot-server/internal/station"
)

const (
	lanXSetExtendedAccessory     = 0x54
	lanXGetExtendedAccessoryInfo = 0x44
)

var _ station.ExtendedAccessoryController = (*Driver)(nil)
var _ station.ExtendedAccessoryStateEventProvider = (*Driver)(nil)

// Success is transport dispatch, not an acknowledgment. GET only requests the
// station's last-command observation; a missing report remains unknown.
func (d *Driver) SetExtendedAccessory(ctx context.Context, command station.ExtendedAccessoryCommand) error {
	packet, err := extendedAccessoryPacket(command)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !d.Capabilities().ExtendedAccessoryControl {
		return station.ErrUnsupported
	}
	if d.Health().Connectivity != station.Online {
		return station.ErrOffline
	}
	if err := d.send(ctx, packet); err != nil {
		return err
	}
	query, _ := extendedInfoPacket(command.Address)
	return d.send(ctx, query)
}

func (d *Driver) ExtendedAccessoryStateEvents() <-chan station.ExtendedAccessoryStateEvent {
	return d.extendedEvents
}

func (d *Driver) observeFirmware(payload []byte, c *net.UDPConn, generation, powerGeneration uint64) {
	value, ok := decodeFirmware(payload)
	if !ok {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed || d.conn != c || d.feedbackGeneration != generation || d.feedbackPowerGeneration != powerGeneration {
		return
	}
	d.firmware = value
}

func (d *Driver) parseExtendedAccessoryInfo(payload []byte, c *net.UDPConn, generation, powerGeneration uint64) {
	e, ok := decodeExtendedInfo(payload)
	if !ok {
		return
	}
	e.ObservedAt = time.Now()
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed || d.conn != c || d.feedbackGeneration != generation || d.feedbackPowerGeneration != powerGeneration {
		return
	}
	// Bounded best-effort observations, keeping the newest report on overflow.
	// Explicit commands request a fresh station report; no command is replayed.
	select {
	case d.extendedEvents <- e:
	default:
		select {
		case <-d.extendedEvents:
		default:
		}
		select {
		case d.extendedEvents <- e:
		default:
		}
	}
}

// Caller holds mu. Retired connections must not leave queued observations or
// a firmware capability that could be attributed to their replacement.
func (d *Driver) invalidateExtendedLocked() {
	d.firmware = 0
	for {
		select {
		case <-d.extendedEvents:
		default:
			return
		}
	}
}
