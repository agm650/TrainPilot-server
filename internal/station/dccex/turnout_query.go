package dccex

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station"
)

const verifiedTurnoutFirmware = "5.6.6"

var (
	ErrTurnoutObjectMissing = errors.New("DCC-EX turnout object is absent")
	ErrTurnoutQueryRefused  = errors.New("DCC-EX turnout query was refused")
	ErrTurnoutProtocol      = errors.New("invalid DCC-EX turnout response")
	ErrTurnoutBindingStale  = errors.New("DCC-EX turnout binding is obsolete")
)

// TurnoutObject is central metadata, never a logical turnout or physical report.
// LinearAddress may be outside the portable range for foreign definitions.
type TurnoutObject struct {
	ID            int
	Kind          string
	LinearAddress int
	Position      station.AccessoryPosition
}

type turnoutBindingState struct {
	preparation           string
	definition            model.DCCEXTurnoutBinding
	verified              bool
	initialized           bool
	position              station.AccessoryPosition
	observationGeneration uint64
}

type turnoutReply struct {
	ids    []int
	object TurnoutObject
	err    error
}

type turnoutRequest struct {
	id                int // negative for inventory; foreign object ID zero is readable
	connectionID      uint64
	done              chan turnoutReply
	object            *TurnoutObject
	refused           bool
	requireAcceptance bool
	accepted          bool
	rejectRefusal     bool
}

var _ station.BasicAccessoryStateQuerier = (*Driver)(nil)

func (d *Driver) BasicAccessoryQueriesSupported() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.turnoutMode == station.AccessoryControlDeclared && d.firmware == verifiedTurnoutFirmware
}

// SetTurnoutBindings installs an immutable desired snapshot, without I/O or
// state promotion. Even a previously initialized output must be revalidated.
func (d *Driver) SetTurnoutBindings(bindings []model.DCCEXTurnoutBinding) error {
	states := make(map[int]turnoutBindingState, len(bindings))
	ids := map[int]bool{}
	for _, b := range bindings {
		if !b.Active {
			continue
		}
		if b.ObjectID < 1 || b.ObjectID > model.MaxDCCEXTurnoutObjectID || b.Revision == 0 || b.LinearAddress < station.MinBasicAccessoryAddress || b.LinearAddress > station.MaxBasicAccessoryAddress || ids[b.ObjectID] {
			return fmt.Errorf("%w: invalid or duplicate binding", ErrTurnoutBindingStale)
		}
		if _, exists := states[b.LinearAddress]; exists {
			return fmt.Errorf("%w: duplicate address", ErrTurnoutBindingStale)
		}
		ids[b.ObjectID] = true
		states[b.LinearAddress] = turnoutBindingState{definition: b}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.finishTurnoutRequestLocked(turnoutReply{err: ErrTurnoutBindingStale})
	d.turnoutBindings = states
	d.turnoutBindingGeneration++
	return nil
}

func (d *Driver) finishTurnoutRequestLocked(reply turnoutReply) {
	if pending := d.turnoutRequest; pending != nil {
		d.turnoutRequest = nil
		pending.done <- reply
	}
}

func (d *Driver) invalidateTurnoutsLocked() {
	d.turnoutBindingGeneration++
	d.finishTurnoutRequestLocked(turnoutReply{err: station.ErrOffline})
	for address, b := range d.turnoutBindings {
		b.initialized = false
		b.verified = false
		d.turnoutBindings[address] = b
	}
	d.publishTurnoutInvalidationLocked()
}

// ListTurnoutObjectIDs reads visible IDs. Hidden objects require targeted reads
// before creation; absence from this list alone never proves an ID is unused.
func (d *Driver) ListTurnoutObjectIDs(ctx context.Context) ([]int, error) {
	reply := d.queryTurnout(ctx, -1, "<JT>\n")
	return reply.ids, reply.err
}

// ReadTurnoutObject fences the definition read with a targeted JT response.
// Unlike generic O/X, that terminal frame identifies the requested object.
// Native commands are processed in stream order by the reviewed 5.6.6 parser.
func (d *Driver) ReadTurnoutObject(ctx context.Context, id int) (TurnoutObject, error) {
	if id < 0 || id > model.MaxDCCEXTurnoutObjectID {
		return TurnoutObject{}, fmt.Errorf("%w: object ID %d", ErrTurnoutProtocol, id)
	}
	reply := d.queryTurnout(ctx, id, fmt.Sprintf("<T %d X>\n<JT %d>\n", id, id))
	return reply.object, reply.err
}

func (d *Driver) queryTurnout(parent context.Context, id int, command string) turnoutReply {
	return d.queryTurnoutWithCheck(parent, id, command, nil)
}

func (d *Driver) queryTurnoutWithCheck(parent context.Context, id int, command string, check func() error) turnoutReply {
	ctx, cancel := context.WithTimeout(parent, defaultDialTimeout)
	defer cancel()
	select {
	case d.turnoutQueryGate <- struct{}{}:
		defer func() { <-d.turnoutQueryGate }()
	case <-ctx.Done():
		return turnoutReply{err: ctx.Err()}
	case <-d.runCtx.Done():
		return turnoutReply{err: station.ErrOffline}
	}
	if check != nil {
		if err := check(); err != nil {
			return turnoutReply{err: err}
		}
	}
	d.mu.Lock()
	if d.turnoutMode != station.AccessoryControlDeclared || d.firmware != verifiedTurnoutFirmware {
		d.mu.Unlock()
		return turnoutReply{err: fmt.Errorf("%w: declared turnout reads require DCC-EX %s", station.ErrUnsupported, verifiedTurnoutFirmware)}
	}
	c, connectionID := d.conn, d.connectionID
	if d.closed || c == nil || d.health.Health().Connectivity != station.Online {
		d.mu.Unlock()
		return turnoutReply{err: station.ErrOffline}
	}
	first := strings.Fields(strings.Trim(strings.SplitN(command, "\n", 2)[0], "<>"))
	mutating := len(first) >= 3 && first[0] == "T" && first[2] != "X"
	pending := &turnoutRequest{id: id, connectionID: connectionID, done: make(chan turnoutReply, 1), requireAcceptance: strings.Contains(command, " DCC "), rejectRefusal: mutating}
	d.turnoutRequest = pending
	d.mu.Unlock()
	if err := d.sendOnConnection(ctx, command, c, connectionID); err != nil {
		d.abandonTurnoutRequest(pending, c, connectionID)
		return turnoutReply{err: err}
	}
	select {
	case reply := <-pending.done:
		if ctx.Err() != nil {
			d.connectionLost(c, connectionID)
			return turnoutReply{err: ctx.Err()}
		}
		d.mu.Lock()
		current := d.conn == c && d.connectionID == connectionID && !d.closed && d.firmware == verifiedTurnoutFirmware
		d.mu.Unlock()
		if !current {
			return turnoutReply{err: station.ErrOffline}
		}
		// Retire undrained or obsolete rounds so late frames cannot satisfy
		// another round. Targeted absence/refusal has a complete terminal fence.
		if reply.err != nil && !errors.Is(reply.err, ErrTurnoutObjectMissing) && !(id >= 0 && errors.Is(reply.err, ErrTurnoutQueryRefused)) {
			d.connectionLost(c, connectionID)
		}
		return reply
	case <-ctx.Done():
		d.abandonTurnoutRequest(pending, c, connectionID)
		return turnoutReply{err: ctx.Err()}
	case <-d.runCtx.Done():
		d.abandonTurnoutRequest(pending, c, connectionID)
		return turnoutReply{err: station.ErrOffline}
	}
}

func (d *Driver) abandonTurnoutRequest(pending *turnoutRequest, c net.Conn, id uint64) {
	d.mu.Lock()
	if d.turnoutRequest == pending {
		d.turnoutRequest = nil
	}
	d.mu.Unlock()
	d.connectionLost(c, id)
}

func (d *Driver) QueryBasicAccessory(ctx context.Context, address int) (station.AccessoryStateEvent, error) {
	if address < station.MinBasicAccessoryAddress || address > station.MaxBasicAccessoryAddress {
		return station.AccessoryStateEvent{}, station.ErrInvalidAccessoryAddress
	}
	d.mu.Lock()
	b, ok := d.turnoutBindings[address]
	id := d.connectionID
	initializationGeneration := d.turnoutBindingGeneration
	d.mu.Unlock()
	if !ok {
		return station.AccessoryStateEvent{}, fmt.Errorf("%w: address has no declared binding", station.ErrUnsupported)
	}
	object, err := d.ReadTurnoutObject(ctx, b.definition.ObjectID)
	if err != nil {
		return station.AccessoryStateEvent{}, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	current, exists := d.turnoutBindings[address]
	if !exists || current.definition != b.definition || d.connectionID != id || d.conn == nil || d.turnoutBindingGeneration != initializationGeneration || current.observationGeneration != b.observationGeneration {
		return station.AccessoryStateEvent{}, ErrTurnoutBindingStale
	}
	if object.Kind != "DCC" || object.LinearAddress != address {
		current.verified = false
		current.initialized = false
		current.observationGeneration++
		d.turnoutBindings[address] = current
		d.publishAccessoryState(station.AccessoryStateEvent{Address: address, State: station.AccessoryReportUnknown, Quality: station.AccessoryReportStation, ObservedAt: time.Now(), Generation: d.feedbackGeneration, PowerGeneration: d.feedbackPowerGeneration, BindingGeneration: d.turnoutBindingGeneration, ObservationGeneration: current.observationGeneration})
		return station.AccessoryStateEvent{}, ErrTurnoutBindingStale
	}
	event := station.AccessoryStateEvent{Address: address, State: station.AccessoryReportUnknown, Quality: station.AccessoryReportStation, ObservedAt: time.Now()}
	event.Generation, event.PowerGeneration, event.BindingGeneration = d.feedbackGeneration, d.feedbackPowerGeneration, d.turnoutBindingGeneration
	if current.verified && current.initialized {
		if current.position != object.Position {
			current.position = object.Position
			current.observationGeneration++
			d.turnoutBindings[address] = current
		}
		event.State, event.Position = station.AccessoryReportKnown, object.Position
		event.ObservationGeneration = current.observationGeneration
		d.publishDeclaredTurnoutChangeLocked(current.definition.ObjectID, object.Position)
	}
	return event, nil
}

func parseTurnoutDefinition(frame string) (TurnoutObject, bool) {
	fields := strings.Fields(strings.TrimSuffix(strings.TrimPrefix(frame, "<H"), ">"))
	if !strings.HasPrefix(frame, "<H") || len(fields) < 2 {
		return TurnoutObject{}, false
	}
	id, err := strconv.Atoi(fields[0])
	if err != nil || id < 0 || id > model.MaxDCCEXTurnoutObjectID {
		return TurnoutObject{}, false
	}
	object := TurnoutObject{ID: id}
	start := 1
	if fields[1] == "DCC" {
		object.Kind = "DCC"
		start = 2
	} else if fields[1] == "SERVO" || fields[1] == "VPIN" || fields[1] == "LCN" {
		object.Kind = fields[1]
		return object, true
	} else {
		object.Kind = "DCC"
	}
	if len(fields) != start+3 {
		return TurnoutObject{}, false
	}
	decoder, e1 := strconv.Atoi(fields[start])
	sub, e2 := strconv.Atoi(fields[start+1])
	state, e3 := strconv.Atoi(fields[start+2])
	if e1 != nil || e2 != nil || e3 != nil || decoder < 0 || decoder > 511 || sub < 0 || sub > 3 || (state != 0 && state != 1) {
		return TurnoutObject{}, false
	}
	object.LinearAddress = (decoder-1)*4 + sub + 1
	object.Position = station.AccessoryPosition1
	if state == 1 {
		object.Position = station.AccessoryPosition2
	}
	return object, true
}

func (d *Driver) handleTurnoutFrame(frame string, connectionID uint64) bool {
	if !strings.HasPrefix(frame, "<jT") && !strings.HasPrefix(frame, "<H") && frame != "<X>" && frame != "<O>" {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed || d.conn == nil || d.connectionID != connectionID {
		return true
	}
	pending := d.turnoutRequest
	if id, position, ok := parseTurnoutChange(frame); ok {
		d.publishDeclaredTurnoutChangeLocked(id, position)
		if pending != nil && pending.connectionID == connectionID && pending.object != nil && id == pending.id {
			pending.object.Position = position
		}
		return true
	}
	if pending == nil || pending.connectionID != connectionID {
		return true
	}
	if frame == "<O>" {
		pending.accepted = true
		return true
	}
	if frame == "<X>" {
		if pending.id < 0 {
			d.finishTurnoutRequestLocked(turnoutReply{err: ErrTurnoutQueryRefused})
		} else {
			pending.refused = true
		}
		return true
	}
	if strings.HasPrefix(frame, "<H") {
		if object, ok := parseTurnoutDefinition(frame); ok && object.ID == pending.id {
			if pending.object != nil && (pending.object.Kind != object.Kind || pending.object.LinearAddress != object.LinearAddress) {
				d.finishTurnoutRequestLocked(turnoutReply{err: ErrTurnoutProtocol})
			} else {
				pending.object = &object
			}
		}
		return true
	}
	fields := strings.Fields(strings.TrimSuffix(strings.TrimPrefix(frame, "<jT"), ">"))
	if pending.id < 0 {
		ids := make([]int, 0, len(fields))
		seen := map[int]bool{}
		for _, field := range fields {
			id, err := strconv.Atoi(field)
			if err != nil || id < 0 || id > model.MaxDCCEXTurnoutObjectID || seen[id] {
				d.finishTurnoutRequestLocked(turnoutReply{err: ErrTurnoutProtocol})
				return true
			}
			seen[id] = true
			ids = append(ids, id)
		}
		d.finishTurnoutRequestLocked(turnoutReply{ids: ids})
		return true
	}
	if len(fields) < 2 {
		return true
	}
	id, err := strconv.Atoi(fields[0])
	if err != nil || id != pending.id {
		return true
	}
	if fields[1] != "X" && fields[1] != "C" && fields[1] != "T" {
		d.finishTurnoutRequestLocked(turnoutReply{err: ErrTurnoutProtocol})
		return true
	}
	if pending.rejectRefusal && pending.refused {
		d.finishTurnoutRequestLocked(turnoutReply{err: ErrTurnoutQueryRefused})
		return true
	}
	if pending.object == nil {
		cause := ErrTurnoutProtocol
		if fields[1] == "X" && pending.refused {
			cause = ErrTurnoutObjectMissing
		} else if pending.refused {
			cause = ErrTurnoutQueryRefused
		}
		d.finishTurnoutRequestLocked(turnoutReply{err: cause})
		return true
	}
	object := *pending.object
	if pending.requireAcceptance && (!pending.accepted || pending.refused) {
		d.finishTurnoutRequestLocked(turnoutReply{err: ErrTurnoutQueryRefused})
		return true
	}
	if fields[1] == "C" {
		object.Position = station.AccessoryPosition1
	} else if fields[1] == "T" {
		object.Position = station.AccessoryPosition2
	}
	d.finishTurnoutRequestLocked(turnoutReply{object: object})
	return true
}

// A two-field H frame is a state broadcast, never a definition. It cannot
// satisfy a definition query or establish that an object is owned/initialized.
func parseTurnoutChange(frame string) (int, station.AccessoryPosition, bool) {
	if !strings.HasPrefix(frame, "<H") {
		return 0, "", false
	}
	fields := strings.Fields(strings.TrimSuffix(strings.TrimPrefix(frame, "<H"), ">"))
	if len(fields) != 2 {
		return 0, "", false
	}
	id, err := strconv.Atoi(fields[0])
	if err != nil || id < 0 || id > model.MaxDCCEXTurnoutObjectID {
		return 0, "", false
	}
	switch fields[1] {
	case "0":
		return id, station.AccessoryPosition1, true
	case "1":
		return id, station.AccessoryPosition2, true
	default:
		return 0, "", false
	}
}
