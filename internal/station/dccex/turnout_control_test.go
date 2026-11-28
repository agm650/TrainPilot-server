package dccex

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station"
)

func preparedTurnoutDriver(t *testing.T) (*Driver, *fakeTCPServer, *turnoutBank) {
	t.Helper()
	d, s := newDeclaredQueryDriver(t)
	bank := installTurnoutBank(s, map[int]TurnoutObject{4: {ID: 4, Kind: "DCC", LinearAddress: 10, Position: station.AccessoryPosition1}})
	s.SendFrame("<p1 MAIN>")
	eventually(t, time.Second, "MAIN power", func() bool { d.mu.Lock(); defer d.mu.Unlock(); return d.trackPower == "on" })
	b := model.DCCEXTurnoutBinding{StationIdentity: "bench", TurnoutID: "t", EndpointID: "A", ObjectID: 4, LinearAddress: 10, CreatedAddress: 10, Revision: 1, Active: true}
	if err := d.SetTurnoutBindings([]model.DCCEXTurnoutBinding{b}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.PrepareTurnoutBinding(context.Background(), b); err != nil {
		t.Fatal(err)
	}
	s.ResetCommands()
	return d, s, bank
}

func TestDeclaredCommandsRequireInitializationAndConfirmSameTarget(t *testing.T) {
	d, s, _ := preparedTurnoutDriver(t)
	command := station.AccessoryCommand{Address: 10, Position: station.AccessoryPosition1}
	if err := d.SetBasicAccessory(context.Background(), command); !errors.Is(err, station.ErrAccessoryInitializationRequired) {
		t.Fatal(err)
	}
	if len(s.Commands()) != 0 {
		t.Fatal("uninitialized ordinary command was sent", s.Commands())
	}
	if err := d.InitializeBasicAccessory(context.Background(), command); err != nil {
		t.Fatal(err)
	}
	event := <-d.AccessoryStateEvents()
	if event.Position != command.Position || event.Quality != station.AccessoryReportStation || !d.AccessoryStateEventCurrent(event) {
		t.Fatal(event)
	}
	if err := d.SetBasicAccessory(context.Background(), command); err != nil {
		t.Fatal("same-target command awaited a missing broadcast", err)
	}
	for _, wire := range s.Commands() {
		if strings.HasPrefix(wire, "<a ") {
			t.Fatal(wire)
		}
	}
	if got := s.Commands(); len(got) != 6 || got[0] != "<T 4 0>" || got[3] != "<T 4 0>" {
		t.Fatal(got)
	}
}

func TestDeclaredRefusedSameTargetDoesNotInitializeOrPromoteState(t *testing.T) {
	d, _, bank := preparedTurnoutDriver(t)
	bank.mu.Lock()
	bank.refuseControl = true
	bank.mu.Unlock()
	command := station.AccessoryCommand{Address: 10, Position: station.AccessoryPosition1}
	if err := d.InitializeBasicAccessory(context.Background(), command); !errors.Is(err, ErrTurnoutQueryRefused) {
		t.Fatal(err)
	}
	d.mu.Lock()
	initialized := d.turnoutBindings[10].initialized
	d.mu.Unlock()
	if initialized {
		t.Fatal("a refused command was initialized from old matching readback")
	}
	for len(d.accessoryEvents) > 0 {
		if event := <-d.accessoryEvents; event.HasKnownPosition() {
			t.Fatal("refused command fabricated a known report", event)
		}
	}
}

func TestDeclaredCommandWithoutReadbackIsNotConfirmed(t *testing.T) {
	d, s, _ := preparedTurnoutDriver(t)
	s.mu.Lock()
	s.onCommand = nil
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := d.InitializeBasicAccessory(ctx, station.AccessoryCommand{Address: 10, Position: station.AccessoryPosition2}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	for len(d.accessoryEvents) > 0 {
		if event := <-d.accessoryEvents; event.HasKnownPosition() {
			t.Fatal(event)
		}
	}
}

func TestDeclaredExternalChangesAndRetiredEvents(t *testing.T) {
	d, s, _ := preparedTurnoutDriver(t)
	if err := d.InitializeBasicAccessory(context.Background(), station.AccessoryCommand{Address: 10, Position: station.AccessoryPosition1}); err != nil {
		t.Fatal(err)
	}
	initial := <-d.AccessoryStateEvents()
	s.SendFrame("<H 4 1>")
	var external station.AccessoryStateEvent
	select {
	case external = <-d.AccessoryStateEvents():
	case <-time.After(time.Second):
		t.Fatal("external state was not published")
	}
	if external.Position != station.AccessoryPosition2 || external.Quality != station.AccessoryReportStation {
		t.Fatal(external)
	}
	if err := d.SetTurnoutBindings(nil); err != nil {
		t.Fatal(err)
	}
	if d.AccessoryStateEventCurrent(initial) || d.AccessoryStateEventCurrent(external) {
		t.Fatal("old binding events remained usable")
	}
}

func TestDeclaredPowerInterruptionRequiresNewInitialization(t *testing.T) {
	d, s, _ := preparedTurnoutDriver(t)
	command := station.AccessoryCommand{Address: 10, Position: station.AccessoryPosition1}
	if err := d.InitializeBasicAccessory(context.Background(), command); err != nil {
		t.Fatal(err)
	}
	old := <-d.AccessoryStateEvents()
	s.SendFrame("<p0 MAIN>")
	eventually(t, time.Second, "power-off invalidation", func() bool {
		d.mu.Lock()
		defer d.mu.Unlock()
		return d.trackPower == "off" && !d.turnoutBindings[10].initialized
	})
	s.SendFrame("<p1 MAIN>")
	eventually(t, time.Second, "power restored", func() bool { d.mu.Lock(); defer d.mu.Unlock(); return d.trackPower == "on" })
	if d.AccessoryStateEventCurrent(old) {
		t.Fatal("old report revived when power returned")
	}
	if err := d.SetBasicAccessory(context.Background(), command); !errors.Is(err, station.ErrAccessoryInitializationRequired) {
		t.Fatal(err)
	}
	if event, err := d.QueryBasicAccessory(context.Background(), 10); err != nil || event.HasKnownPosition() {
		t.Fatal(event, err)
	}
}

func TestDeclaredLocalRefusalPreservesIndependentInitializedOutput(t *testing.T) {
	d, s, bank := preparedTurnoutDriver(t)
	bindings := []model.DCCEXTurnoutBinding{
		{StationIdentity: "bench", TurnoutID: "a", EndpointID: "A", ObjectID: 4, LinearAddress: 10, CreatedAddress: 10, Revision: 1, Active: true},
		{StationIdentity: "bench", TurnoutID: "b", EndpointID: "B", ObjectID: 5, LinearAddress: 11, CreatedAddress: 11, Revision: 1, Active: true},
	}
	bank.mu.Lock()
	bank.objects[5] = TurnoutObject{ID: 5, Kind: "DCC", LinearAddress: 11, Position: station.AccessoryPosition1}
	bank.mu.Unlock()
	if err := d.SetTurnoutBindings(bindings); err != nil {
		t.Fatal(err)
	}
	for _, binding := range bindings {
		if _, err := d.PrepareTurnoutBinding(context.Background(), binding); err != nil {
			t.Fatal(err)
		}
		if err := d.InitializeBasicAccessory(context.Background(), station.AccessoryCommand{Address: binding.LinearAddress, Position: station.AccessoryPosition1}); err != nil {
			t.Fatal(err)
		}
	}
	bank.mu.Lock()
	bank.refuseControl = true
	bank.refuseObject = 5
	bank.mu.Unlock()
	if err := d.SetBasicAccessory(context.Background(), station.AccessoryCommand{Address: 11, Position: station.AccessoryPosition2}); !errors.Is(err, ErrTurnoutQueryRefused) {
		t.Fatal(err)
	}
	if err := d.SetBasicAccessory(context.Background(), station.AccessoryCommand{Address: 10, Position: station.AccessoryPosition2}); err != nil {
		t.Fatal("independent output lost readiness", err)
	}
	if s.AcceptCount() != 1 {
		t.Fatal("identified local refusal unnecessarily reset the transport")
	}
}
