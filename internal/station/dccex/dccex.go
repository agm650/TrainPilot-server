package dccex

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/agm650/TrainPilot-server/internal/station"
)

const (
	defaultReconnectInterval = time.Second
	defaultDialTimeout       = 2 * time.Second
)

type dialFunc func(context.Context, string) (net.Conn, error)

type Driver struct {
	address                  string
	turnoutMode              station.AccessoryControlMode
	turnoutQueryGate         chan struct{}
	turnoutRequest           *turnoutRequest
	turnoutBindings          map[int]turnoutBindingState
	turnoutBindingGeneration uint64
	mu                       sync.Mutex
	writeMu                  sync.Mutex
	conn                     net.Conn
	connectionID             uint64
	feedbackGeneration       uint64
	feedbackPowerGeneration  uint64
	firmware                 string
	trackPower               string
	reconnecting             bool
	closed                   bool
	dial                     dialFunc
	reconnectInterval        time.Duration
	feedback                 chan station.FeedbackEvent
	accessoryEvents          chan station.AccessoryStateEvent
	statusEvents             chan station.Status
	health                   station.HealthTracker
	runCtx                   context.Context
	cancel                   context.CancelFunc
	closeOnce                sync.Once
	wg                       sync.WaitGroup
}

var _ station.HealthProvider = (*Driver)(nil)
var _ station.StatusEventProvider = (*Driver)(nil)
var _ station.AccessoryStateEventProvider = (*Driver)(nil)
var _ station.CommandStation = (*Driver)(nil)

func NewTCP(address string, offlineAfter time.Duration) *Driver {
	d, _ := NewTCPWithTurnoutMode(address, offlineAfter, station.AccessoryControlRaw)
	return d
}

// NewTCPWithTurnoutMode validates the mode before allocating resources. The
// declared mode fails closed until its objects have been prepared; it never
// silently falls back to raw commands.
func NewTCPWithTurnoutMode(address string, offlineAfter time.Duration, mode station.AccessoryControlMode) (*Driver, error) {
	if !mode.Valid() {
		return nil, fmt.Errorf("DCC-EX turnout mode must be raw or declared: %q", mode)
	}
	runCtx, cancel := context.WithCancel(context.Background())
	dialer := &net.Dialer{Timeout: defaultDialTimeout}
	return &Driver{
		address:            address,
		turnoutMode:        mode,
		turnoutQueryGate:   make(chan struct{}, 1),
		turnoutBindings:    map[int]turnoutBindingState{},
		feedbackGeneration: 1,
		dial: func(ctx context.Context, address string) (net.Conn, error) {
			return dialer.DialContext(ctx, "tcp", address)
		},
		reconnectInterval: defaultReconnectInterval,
		feedback:          make(chan station.FeedbackEvent, 64),
		accessoryEvents:   make(chan station.AccessoryStateEvent, 64),
		statusEvents:      make(chan station.Status, 16),
		health:            station.NewHealthTracker(offlineAfter),
		runCtx:            runCtx,
		cancel:            cancel,
	}, nil
}
func (d *Driver) Connect(ctx context.Context) error {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return station.ErrOffline
	}
	if d.conn != nil {
		d.mu.Unlock()
		return errors.New("DCC-EX driver is already connected")
	}
	d.mu.Unlock()

	c, err := d.dial(ctx, d.address)
	if err != nil {
		return err
	}
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		_ = c.Close()
		return station.ErrOffline
	}
	if d.conn != nil {
		d.mu.Unlock()
		_ = c.Close()
		return errors.New("DCC-EX driver is already connected")
	}
	d.conn = c
	d.connectionID++
	connectionID := d.connectionID
	d.health.Connected()
	d.health.ValidResponse()
	d.wg.Add(1)
	d.mu.Unlock()
	d.publishHealthStatus()
	go d.readLoop(c, connectionID)
	d.startDiscovery(c, connectionID)
	return nil
}
func (d *Driver) Close() error {
	var closeErr error
	d.closeOnce.Do(func() {
		d.mu.Lock()
		d.closed = true
		d.invalidateTurnoutsLocked()
		d.firmware = ""
		d.trackPower = "unknown"
		c := d.conn
		d.conn = nil
		d.mu.Unlock()
		d.cancel()
		if c != nil {
			closeErr = c.Close()
		}
		d.wg.Wait()
	})
	return closeErr
}
func (d *Driver) Health() station.Health { return d.health.Health() }
func (d *Driver) Capabilities() station.Capabilities {
	d.mu.Lock()
	supported := d.firmware == verifiedExtendedFirmware
	binarySupported := d.turnoutMode == station.AccessoryControlRaw || d.firmware == verifiedTurnoutFirmware
	d.mu.Unlock()
	caps := station.Capabilities{Driver: "dccex", TrackPower: true, LocomotiveControl: true, Functions: 69, MaxFunctionNumber: 68, AccessoryControl: binarySupported, Feedback: true, ExtendedAccessoryControl: supported}
	if supported {
		limits := station.PortableExtendedAccessoryLimits()
		limits.MaxAspect = 31
		caps.ExtendedAccessoryLimits = &limits
	}
	return caps
}
func (d *Driver) send(ctx context.Context, command string) error {
	return d.sendOnConnection(ctx, command, nil, 0)
}

func (d *Driver) sendOnConnection(ctx context.Context, command string, expected net.Conn, expectedID uint64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// A queued command must honor cancellation while another write is blocked.
	if !d.writeMu.TryLock() {
		ticker := time.NewTicker(time.Millisecond)
		defer ticker.Stop()
		for !d.writeMu.TryLock() {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-d.runCtx.Done():
				return station.ErrOffline
			case <-ticker.C:
			}
		}
	}
	defer d.writeMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}

	d.mu.Lock()
	c := d.conn
	connectionID := d.connectionID
	firmware := d.firmware
	d.mu.Unlock()
	if c == nil || (expected != nil && (c != expected || connectionID != expectedID)) {
		return station.ErrOffline
	}
	if strings.HasPrefix(command, "<A ") && firmware != verifiedExtendedFirmware {
		return station.ErrUnsupported
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = c.SetWriteDeadline(deadline)
	} else {
		_ = c.SetWriteDeadline(time.Time{})
	}
	interrupted := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { _ = c.SetWriteDeadline(time.Now()); close(interrupted) })
	defer func() {
		if !stop() {
			<-interrupted
		}
	}()
	written, err := io.WriteString(c, command)
	if err == nil && written != len(command) {
		err = io.ErrShortWrite
	}
	if err != nil {
		d.connectionLost(c, connectionID)
		if ctx.Err() != nil {
			return errors.Join(ctx.Err(), station.ErrOffline)
		}
		var timeout net.Error
		if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) && errors.As(err, &timeout) && timeout.Timeout() {
			return errors.Join(context.DeadlineExceeded, station.ErrOffline)
		}
		return fmt.Errorf("%w: DCC-EX write failed: %v", station.ErrOffline, err)
	}
	return ctx.Err()
}
func (d *Driver) SetTrackPower(ctx context.Context, on bool) error {
	if on {
		return d.send(ctx, "<1>\n")
	}
	return d.send(ctx, "<0>\n")
}
func (d *Driver) EmergencyStop(ctx context.Context) error { return d.send(ctx, "<!>\n") }
func (d *Driver) SetLocoSpeed(ctx context.Context, address int, speed float64, direction station.Direction) error {
	if speed < 0 || speed > 1 {
		return fmt.Errorf("speed out of range")
	}
	if !direction.Valid() {
		return station.ErrUnsupported
	}
	step := int(math.Round(speed * 126))
	dir := 0
	if direction == station.Forward {
		dir = 1
	}
	return d.send(ctx, fmt.Sprintf("<t %d %d %d>\n", address, step, dir))
}
func (d *Driver) SetLocoFunction(ctx context.Context, address, fn int, on bool) error {
	if fn < 0 || fn > d.Capabilities().MaxFunctionNumber {
		return station.ErrUnsupported
	}
	state := 0
	if on {
		state = 1
	}
	return d.send(ctx, fmt.Sprintf("<F %d %d %d>\n", address, fn, state))
}
func (d *Driver) SetBasicAccessory(ctx context.Context, command station.AccessoryCommand) error {
	if err := command.Validate(); err != nil {
		return err
	}
	if d.turnoutMode == station.AccessoryControlDeclared {
		return d.setDeclaredAccessory(ctx, command, false)
	}
	activate := 0
	if command.Position == station.AccessoryPosition2 {
		activate = 1
	}
	if err := d.send(ctx, fmt.Sprintf("<a %d %d>\n", command.Address, activate)); err != nil {
		return err
	}
	d.publishAccessoryState(station.AccessoryStateEvent{
		Address:    command.Address,
		Position:   command.Position,
		State:      station.AccessoryReportKnown,
		Quality:    station.AccessoryReportAssumed,
		ObservedAt: time.Now(),
	})
	return nil
}
func (d *Driver) Feedback() <-chan station.FeedbackEvent { return d.feedback }
func (d *Driver) StatusEvents() <-chan station.Status    { return d.statusEvents }
func (d *Driver) AccessoryStateEvents() <-chan station.AccessoryStateEvent {
	return d.accessoryEvents
}
func (d *Driver) readLoop(c net.Conn, connectionID uint64) {
	defer d.wg.Done()
	d.mu.Lock()
	generation, powerGeneration := d.feedbackGeneration, d.feedbackPowerGeneration
	d.mu.Unlock()
	scanner := bufio.NewScanner(c)
	scanner.Split(splitFrames)
	for scanner.Scan() {
		frame := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(frame, "<") || !strings.HasSuffix(frame, ">") {
			continue
		}
		if !d.recordValidResponse(connectionID) {
			return
		}
		if d.handleControlFrame(frame, connectionID) {
			continue
		}
		if d.handleTurnoutFrame(frame, connectionID) {
			continue
		}
		d.handleFeedbackFrame(frame, generation, powerGeneration)
	}
	d.connectionLost(c, connectionID)
}

func (d *Driver) handleFrame(frame string) {
	d.mu.Lock()
	generation, powerGeneration := d.feedbackGeneration, d.feedbackPowerGeneration
	d.mu.Unlock()
	d.handleFeedbackFrame(frame, generation, powerGeneration)
}

func (d *Driver) handleFeedbackFrame(frame string, generation, powerGeneration uint64) {
	var id int
	var state int
	if _, err := fmt.Sscanf(frame, "<Q %d>", &id); err == nil {
		d.publish(station.FeedbackEvent{Source: "dccex", Kind: "sensor", Address: id, Active: true, Generation: generation, PowerGeneration: powerGeneration})
		return
	}
	if _, err := fmt.Sscanf(frame, "<q %d>", &id); err == nil {
		d.publish(station.FeedbackEvent{Source: "dccex", Kind: "sensor", Address: id, Active: false, Generation: generation, PowerGeneration: powerGeneration})
		return
	}
	if _, err := fmt.Sscanf(frame, "<S %d %d>", &id, &state); err == nil {
		d.publish(station.FeedbackEvent{Source: "dccex", Kind: "sensor", Address: id, Active: state != 0, Generation: generation, PowerGeneration: powerGeneration})
	}
}

func (d *Driver) recordValidResponse(connectionID uint64) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed || d.conn == nil || d.connectionID != connectionID {
		return false
	}
	d.health.ValidResponse()
	return true
}

func (d *Driver) connectionLost(c net.Conn, connectionID uint64) {
	d.mu.Lock()
	if d.conn == nil || d.connectionID != connectionID {
		d.mu.Unlock()
		_ = c.Close()
		return
	}
	d.conn = nil
	d.firmware = ""
	d.trackPower = "unknown"
	d.health.CommunicationError()
	d.feedbackGeneration++
	d.invalidateTurnoutsLocked()
	startReconnect := !d.closed && !d.reconnecting
	if startReconnect {
		d.reconnecting = true
		d.wg.Add(1)
	}
	d.mu.Unlock()
	_ = c.Close()
	d.publishHealthStatus()
	if startReconnect {
		go d.reconnectLoop()
	}
}

func (d *Driver) reconnectLoop() {
	defer d.wg.Done()
	connected := false
	defer func() {
		if !connected {
			d.mu.Lock()
			d.reconnecting = false
			d.mu.Unlock()
		}
	}()

	for {
		c, err := d.dial(d.runCtx, d.address)
		if err == nil {
			d.mu.Lock()
			if d.closed || d.runCtx.Err() != nil {
				d.mu.Unlock()
				_ = c.Close()
				return
			}
			d.conn = c
			d.connectionID++
			connectionID := d.connectionID
			d.reconnecting = false
			connected = true
			d.health.ValidResponse()
			d.wg.Add(1)
			d.mu.Unlock()
			d.publishHealthStatus()
			go d.readLoop(c, connectionID)
			d.startDiscovery(c, connectionID)
			return
		}
		if d.runCtx.Err() != nil {
			return
		}
		d.health.CommunicationError()
		d.publishHealthStatus()

		interval := d.reconnectInterval
		if interval <= 0 {
			interval = defaultReconnectInterval
		}
		timer := time.NewTimer(interval)
		select {
		case <-d.runCtx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return
		case <-timer.C:
			d.publishHealthStatus()
		}
	}
}

func (d *Driver) publishHealthStatus() {
	status := d.currentStatus()
	select {
	case d.statusEvents <- status:
	default:
		select {
		case <-d.statusEvents:
		default:
		}
		select {
		case d.statusEvents <- status:
		default:
		}
	}
}
func (d *Driver) publish(e station.FeedbackEvent) {
	select {
	case d.feedback <- e:
	case <-d.runCtx.Done():
	}
}
func (d *Driver) publishAccessoryState(event station.AccessoryStateEvent) {
	select {
	case d.accessoryEvents <- event:
	default:
		if event.InvalidateAll {
			select {
			case <-d.accessoryEvents:
			default:
			}
			select {
			case d.accessoryEvents <- event:
			default:
			}
		}
	}
}
func splitFrames(data []byte, atEOF bool) (advance int, token []byte, err error) {
	start := strings.IndexByte(string(data), '<')
	if start < 0 {
		if atEOF {
			return len(data), nil, nil
		}
		return 0, nil, nil
	}
	end := strings.IndexByte(string(data[start:]), '>')
	if end < 0 {
		if atEOF {
			return len(data), data[start:], nil
		}
		return 0, nil, nil
	}
	end += start
	return end + 1, data[start : end+1], nil
}
