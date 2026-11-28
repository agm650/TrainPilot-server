package dccex

import (
	"context"
	"errors"
	"net"
	"reflect"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station"
)

func newDeclaredQueryDriver(t *testing.T) (*Driver, *fakeTCPServer) {
	t.Helper()
	s := newFakeTCPServer(t)
	d, err := NewTCPWithTurnoutMode(s.address, time.Second, station.AccessoryControlDeclared)
	if err != nil {
		t.Fatal(err)
	}
	d.reconnectInterval = testReconnectInterval
	t.Cleanup(func() { _ = d.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := d.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	eventually(t, time.Second, "connection", func() bool { return s.ActiveConnections() == 1 })
	eventually(t, time.Second, "initial discovery", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.discoveryRequests == 1 })
	s.SendFrame("<iDCC-EX V-5.6.6 / MEGA / STANDARD>")
	eventually(t, time.Second, "identity", func() bool { d.mu.Lock(); defer d.mu.Unlock(); return d.firmware == verifiedTurnoutFirmware })
	return d, s
}

func TestDeclaredInventoryAndTargetedReads(t *testing.T) {
	d, s := newDeclaredQueryDriver(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	inventory := make(chan turnoutReply, 1)
	go func() { ids, err := d.ListTurnoutObjectIDs(ctx); inventory <- turnoutReply{ids: ids, err: err} }()
	eventually(t, time.Second, "inventory query", func() bool { return len(s.Commands()) == 1 })
	s.SendFrame("<jT 0 4 19>")
	result := <-inventory
	if result.err != nil || !reflect.DeepEqual(result.ids, []int{0, 4, 19}) {
		t.Fatal(result)
	}
	for _, tc := range []struct {
		frames   string
		kind     string
		address  int
		position station.AccessoryPosition
		err      error
	}{
		{"<H 4 DCC 3 1 1><H 4 3 1 1><jT 4 T \"test turnout\">", "DCC", 10, station.AccessoryPosition2, nil},
		// Hidden object: absent from JT, but the targeted definition still exists.
		{"<H 4 VPIN 100 0><jT 4 X>", "VPIN", 0, "", nil},
		{"<X><jT 4 X>", "", 0, "", ErrTurnoutObjectMissing},
		{"<X><jT 4 C \"present\">", "", 0, "", ErrTurnoutQueryRefused},
	} {
		s.ResetCommands()
		go func() {
			object, err := d.ReadTurnoutObject(ctx, 4)
			inventory <- turnoutReply{object: object, err: err}
		}()
		eventually(t, time.Second, "targeted definition and terminal query", func() bool { return len(s.Commands()) == 2 })
		if got := s.Commands(); !reflect.DeepEqual(got, []string{"<T 4 X>", "<JT 4>"}) {
			t.Fatal(got)
		}
		s.SendFrame(tc.frames)
		result := <-inventory
		if !errors.Is(result.err, tc.err) || result.object.Kind != tc.kind || result.object.LinearAddress != tc.address || result.object.Position != tc.position {
			t.Fatal(tc, result)
		}
	}
}

func TestDeclaredReadDoesNotPromoteInitialState(t *testing.T) {
	d, s := newDeclaredQueryDriver(t)
	binding := model.DCCEXTurnoutBinding{StationIdentity: "bench", TurnoutID: "t", EndpointID: "A", ObjectID: 4, LinearAddress: 10, Revision: 1, Active: true}
	if err := d.SetTurnoutBindings([]model.DCCEXTurnoutBinding{binding}); err != nil {
		t.Fatal(err)
	}
	result := make(chan station.AccessoryStateEvent, 1)
	errorsCh := make(chan error, 1)
	go func() {
		event, err := d.QueryBasicAccessory(context.Background(), 10)
		result <- event
		errorsCh <- err
	}()
	eventually(t, time.Second, "read", func() bool { return len(s.Commands()) == 2 })
	// Split/grouped bytes and duplicate reports must retain the initialization gate.
	s.mu.Lock()
	var connection net.Conn
	for c := range s.connections {
		connection = c
	}
	s.mu.Unlock()
	for _, fragment := range []string{"noise<H 4 DC", "C 3 1 1>", "<H 4 1><jT 4 T \"name\">"} {
		if _, err := connection.Write([]byte(fragment)); err != nil {
			t.Fatal(err)
		}
	}
	event := <-result
	if err := <-errorsCh; err != nil || event.HasKnownPosition() || event.State != station.AccessoryReportUnknown || event.Quality != station.AccessoryReportStation {
		t.Fatal(event, err)
	}
	select {
	case e := <-d.AccessoryStateEvents():
		t.Fatal("initial state was published", e)
	default:
	}
	// A metadata reload still does not invent an initialization or physical quality.
	if err := d.SetTurnoutBindings([]model.DCCEXTurnoutBinding{binding, binding}); !errors.Is(err, ErrTurnoutBindingStale) {
		t.Fatal(err)
	}
}

func TestDeclaredQueryCancellationRetiresStreamAndDoesNotBlockStop(t *testing.T) {
	d, s := newDeclaredQueryDriver(t)
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() { _, err := d.ReadTurnoutObject(ctx, 4); result <- err }()
	eventually(t, time.Second, "query dispatched", func() bool { return len(s.Commands()) == 2 })
	stopCtx, stopCancel := context.WithTimeout(context.Background(), time.Second)
	defer stopCancel()
	if err := d.EmergencyStop(stopCtx); err != nil {
		t.Fatal("read blocked emergency stop", err)
	}
	eventually(t, time.Second, "stop dispatched", func() bool { return len(s.Commands()) == 3 })
	d.mu.Lock()
	oldID := d.connectionID
	d.mu.Unlock()
	cancel()
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	eventually(t, time.Second, "new stream", func() bool { return s.AcceptCount() >= 2 && s.ActiveConnections() == 1 })
	// Old stream frames cannot populate metadata or satisfy another request.
	d.handleTurnoutFrame("<H 4 DCC 3 1 1>", oldID)
	d.handleTurnoutFrame("<jT 4 T \"old\">", oldID)
	if _, err := d.ReadTurnoutObject(context.Background(), 4); !errors.Is(err, station.ErrUnsupported) {
		t.Fatal("reconnection reused firmware identity", err)
	}
	s.SendFrame("<iDCC-EX V-5.6.6 / MEGA>")
	eventually(t, time.Second, "fresh identity", func() bool { return d.BasicAccessoryQueriesSupported() })
	s.ResetCommands()
	go func() {
		object, err := d.ReadTurnoutObject(context.Background(), 4)
		if err == nil && object.Position != station.AccessoryPosition1 {
			err = errors.New("old state accepted")
		}
		result <- err
	}()
	eventually(t, time.Second, "new query", func() bool { return len(s.Commands()) == 2 })
	d.handleTurnoutFrame("<H 4 DCC 3 1 1>", oldID)
	d.handleTurnoutFrame("<jT 4 T \"old\">", oldID)
	d.mu.Lock()
	stillPending := d.turnoutRequest != nil
	d.mu.Unlock()
	if !stillPending {
		t.Fatal("retired reader satisfied a new request")
	}
	s.SendFrame("<H 4 DCC 3 1 0><jT 4 C \"fresh\">")
	if err := <-result; err != nil {
		t.Fatal(err)
	}
}

func TestDeclaredQueryTimeoutAndConfigurationRetirement(t *testing.T) {
	for _, change := range []bool{false, true} {
		t.Run(map[bool]string{false: "timeout", true: "binding change"}[change], func(t *testing.T) {
			d, s := newDeclaredQueryDriver(t)
			ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
			defer cancel()
			result := make(chan error, 1)
			go func() { _, err := d.ReadTurnoutObject(ctx, 4); result <- err }()
			eventually(t, time.Second, "read", func() bool { return len(s.Commands()) == 2 })
			if change {
				if err := d.SetTurnoutBindings(nil); err != nil {
					t.Fatal(err)
				}
			}
			err := <-result
			want := context.DeadlineExceeded
			if change {
				want = ErrTurnoutBindingStale
			}
			if !errors.Is(err, want) {
				t.Fatal(err)
			}
		})
	}
}

func TestDeclaredQueryUnsupportedAndMalformedFrames(t *testing.T) {
	d := NewTCP("unused", time.Second)
	defer d.Close()
	if station.CanQueryBasicAccessories(d) {
		t.Fatal("raw mode advertised fresh querying")
	}
	if _, err := d.ListTurnoutObjectIDs(context.Background()); !errors.Is(err, station.ErrUnsupported) {
		t.Fatal(err)
	}
	for _, frame := range []string{"<H 4 DCC 3 1 8>", "<H 4 DCC 3 9 1>", "<H -1 DCC 3 1 1>", "<H 4 1>", "<H 4 DCC 3 x 1>"} {
		if _, ok := parseTurnoutDefinition(frame); ok {
			t.Fatal("malformed definition accepted", frame)
		}
	}
	declared, s := newDeclaredQueryDriver(t)
	result := make(chan turnoutReply, 1)
	go func() {
		ids, err := declared.ListTurnoutObjectIDs(context.Background())
		result <- turnoutReply{ids: ids, err: err}
	}()
	eventually(t, time.Second, "inventory", func() bool { return len(s.Commands()) == 1 })
	s.SendFrame("<jT 4 4>")
	if got := <-result; !errors.Is(got.err, ErrTurnoutProtocol) {
		t.Fatal(got)
	}
}

func TestDeclaredQueriesRequireCurrentVerifiedFirmware(t *testing.T) {
	d, s := newDeclaredQueryDriver(t)
	s.SendFrame("<iDCC-EX V-5.7.0 / MEGA>")
	eventually(t, time.Second, "unverified identity", func() bool { return !d.BasicAccessoryQueriesSupported() })
	if _, err := d.ReadTurnoutObject(context.Background(), 4); !errors.Is(err, station.ErrUnsupported) {
		t.Fatal(err)
	}
	if len(s.Commands()) != 0 {
		t.Fatal("unverified firmware received turnout commands", s.Commands())
	}
}

func TestDeclaredStateAndDefinitionFramesRemainDistinct(t *testing.T) {
	if id, position, ok := parseTurnoutChange("<H 0 1>"); !ok || id != 0 || position != station.AccessoryPosition2 {
		t.Fatal(id, position, ok)
	}
	for _, frame := range []string{"<H 4 DCC 3 1 1>", "<H 4 2>", "<H -1 0>"} {
		if _, _, ok := parseTurnoutChange(frame); ok {
			t.Fatal(frame)
		}
	}
}
