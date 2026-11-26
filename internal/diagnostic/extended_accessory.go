// Package diagnostic provides explicit, one-shot extended-accessory diagnostics.
package diagnostic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/agm650/TrainPilot-server/internal/client"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/station/dccex"
	"github.com/agm650/TrainPilot-server/internal/station/simulator"
	"github.com/agm650/TrainPilot-server/internal/station/z21"
)

const DefaultTimeout = 5 * time.Second

type Options struct {
	Driver         string
	Address        int
	Aspect         int
	StationAddress string
	DryRun         bool
	Timeout        time.Duration
}

// Record describes transport intent/result, never physical acknowledgment.
// Packet fields describe the z21 LAN SET datagram, not the rail-level DCC packet.
type Record struct {
	Event             string               `json:"event"`
	At                time.Time            `json:"at"`
	Mode              string               `json:"mode"`
	Driver            string               `json:"driver"`
	Address           int                  `json:"address"`
	ConvertedAddress  *int                 `json:"convertedAddress"`
	Aspect            int                  `json:"aspect"`
	Transport         string               `json:"transport"`
	PacketHex         string               `json:"packetHex,omitempty"`
	PacketBinary      string               `json:"packetBinary,omitempty"`
	XOR               *string              `json:"xor"`
	CommandText       string               `json:"commandText,omitempty"`
	StationAddress    string               `json:"stationAddress,omitempty"`
	SignalID          string               `json:"signalId,omitempty"`
	SignalAspect      model.SignalAspectID `json:"signalAspect,omitempty"`
	Result            string               `json:"result"`
	DispatchAttempted bool                 `json:"dispatchAttempted"`
	PhysicalState     string               `json:"physicalState"`
	Error             string               `json:"error,omitempty"`
}

// Preview validates and encodes without DNS, sockets, authentication or writes.
func Preview(o Options) (Record, error) {
	r := Record{Event: "diagnostic.extended_accessory", Driver: o.Driver, Address: o.Address, Aspect: o.Aspect, PhysicalState: "unknown"}
	command := station.ExtendedAccessoryCommand{Address: o.Address, Aspect: o.Aspect}
	if err := command.Validate(); err != nil {
		return r, err
	}
	switch o.Driver {
	case "z21":
		packet, err := z21.EncodeExtendedAccessory(command)
		if err != nil {
			return r, err
		}
		raw := int(packet[5])<<8 | int(packet[6])
		r.ConvertedAddress = &raw
		r.Transport = "udp"
		r.PacketHex = fmt.Sprintf("% x", packet)
		bits := make([]string, len(packet))
		for i, b := range packet {
			bits[i] = fmt.Sprintf("%08b", b)
		}
		r.PacketBinary = strings.Join(bits, " ")
		checksum := fmt.Sprintf("0x%02x", packet[len(packet)-1])
		r.XOR = &checksum
	case "dccex":
		text, err := dccex.EncodeExtendedAccessory(command)
		if err != nil {
			return r, err
		}
		r.ConvertedAddress = &o.Address
		r.Transport, r.CommandText = "tcp", text
	case "simulator":
		r.Transport = "in-memory"
	default:
		return r, fmt.Errorf("unknown station driver %q; use z21, dccex or simulator", o.Driver)
	}
	return r, nil
}

func finish(out io.Writer, r Record, err error) error {
	r.At = time.Now().UTC()
	if err != nil {
		r.Result, r.Error = "failed", err.Error()
	}
	if logErr := json.NewEncoder(out).Encode(r); logErr != nil {
		return errors.Join(err, logErr)
	}
	return err
}

// RunStandalone is a bench tool. It never enables real track power, retries an
// aspect command, or restores a previous aspect on shutdown/reconnection.
func RunStandalone(ctx context.Context, o Options, out io.Writer) (err error) {
	r, err := Preview(o)
	r.Mode, r.StationAddress = "standalone", o.StationAddress
	defer func() { err = finish(out, r, err) }()
	if err != nil {
		return err
	}
	if o.Timeout <= 0 {
		return errors.New("--timeout must be positive")
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if o.DryRun {
		r.Result = "dry_run"
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	s, err := standaloneStation(o)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := s.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	if err = s.Connect(ctx); err != nil {
		return err
	}
	if sim, ok := s.(*simulator.Simulator); ok {
		// A fresh, disposable virtual bench, independent of a running server.
		sim.SetTrackPowerState(true)
	}
	if err = waitReady(ctx, s); err != nil {
		return err
	}
	r.DispatchAttempted = true
	if err = station.SendExtendedAccessory(ctx, s, station.ExtendedAccessoryCommand{Address: o.Address, Aspect: o.Aspect}); err != nil {
		// A transport failure can follow a partial write or the z21 GET after
		// SET. It must not imply that the aspect was definitely not sent.
		return err
	}
	r.Result = "dispatched"
	return nil
}

func standaloneStation(o Options) (station.CommandStation, error) {
	if o.Driver == "simulator" {
		if o.StationAddress != "" {
			return nil, errors.New("simulator does not use --station-address")
		}
		return simulator.New(), nil
	}
	host, port, err := net.SplitHostPort(o.StationAddress)
	n, portErr := strconv.Atoi(port)
	if err != nil || host == "" || portErr != nil || n < 1 || n > 65535 {
		return nil, errors.New("--station-address must be an explicit host:port (IPv6: [host]:port)")
	}
	switch o.Driver {
	case "z21":
		return z21.New(o.StationAddress, station.DefaultOfflineAfter, 100*time.Millisecond), nil
	case "dccex":
		return dccex.NewTCP(o.StationAddress, station.DefaultOfflineAfter), nil
	default:
		return nil, station.ErrUnsupported
	}
}

func waitReady(ctx context.Context, s station.CommandStation) error {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		status, err := s.(station.StatusProvider).Status(ctx)
		if err != nil {
			return fmt.Errorf("station discovery: %w", err)
		}
		if status.TrackPower == "off" || status.EmergencyStop || status.ShortCircuit || status.InternalShortCircuit || status.ExternalShortCircuit || status.PowerLost || status.ProgrammingMode {
			return errors.New("station must have track power on, without emergency stop, short circuit or programming mode")
		}
		if status.Connectivity == station.Online && status.TrackPower == "on" && s.Capabilities().ExtendedAccessoryControl {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("station not ready: require online, known track power ON and extended-accessory firmware support (z21 >=1.40, DCC-EX 5.6.6): %w", ctx.Err())
		case <-ticker.C:
		}
	}
}

// RunServer resolves a configured endpoint to its symbolic aspect. Only the
// existing signal API dispatches, retaining authorization and all safety checks.
// Dry-run reads configuration; it is not a safety approval for a future command.
func RunServer(ctx context.Context, c *client.Client, o Options, out io.Writer) (err error) {
	r, err := Preview(o)
	r.Mode = "server"
	defer func() { err = finish(out, r, err) }()
	if err != nil {
		return err
	}
	if o.Timeout <= 0 {
		return errors.New("--timeout must be positive")
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	info, err := c.SystemInfo(ctx)
	if err != nil {
		return err
	}
	if info.Station.Driver != o.Driver {
		return fmt.Errorf("server driver %q does not match --driver %q", info.Station.Driver, o.Driver)
	}
	signals, err := c.Signals(ctx)
	if err != nil {
		return err
	}
	var matches []model.SignalDefinition
	for _, signal := range signals {
		d := signal.Definition
		if d.Endpoint.Kind == model.SignalEndpointDCCExtended && d.Endpoint.LinearAddress == o.Address {
			matches = append(matches, d)
		}
	}
	if len(matches) != 1 {
		return fmt.Errorf("address %d must match exactly one configured signal; found %d", o.Address, len(matches))
	}
	d := matches[0]
	r.SignalID = d.ID
	count := 0
	for aspect, code := range d.Endpoint.AspectCodes {
		if code == o.Aspect {
			r.SignalAspect = aspect
			count++
		}
	}
	if count != 1 {
		return fmt.Errorf("code %d must match exactly one configured aspect of signal %q", o.Aspect, d.ID)
	}
	if o.DryRun {
		r.Result = "dry_run"
		return nil
	}
	r.DispatchAttempted = true
	if err = c.SetSignalAspect(ctx, d.ID, r.SignalAspect); err != nil {
		return err
	}
	r.Result = "dispatched"
	return nil
}
