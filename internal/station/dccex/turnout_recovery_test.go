package dccex

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station"
)

func TestDeclaredReconnectPreservesObjectsButRequiresExplicitInitialization(t *testing.T) {
	d, s, _ := preparedTurnoutDriver(t)
	command := station.AccessoryCommand{Address: 10, Position: station.AccessoryPosition1}
	if err := d.InitializeBasicAccessory(context.Background(), command); err != nil {
		t.Fatal(err)
	}
	old := d.BasicAccessorySynchronization(10)
	event := <-d.AccessoryStateEvents()
	d.mu.Lock()
	connection, id := d.conn, d.connectionID
	d.mu.Unlock()
	d.connectionLost(connection, id)
	if d.BasicAccessorySynchronization(10).Ready || d.AccessoryStateEventCurrent(event) {
		t.Fatal("connection loss retained current observations")
	}
	eventually(t, time.Second, "reconnection and identity", func() bool { return s.AcceptCount() >= 2 && d.BasicAccessoryQueriesSupported() })
	b := model.DCCEXTurnoutBinding{StationIdentity: "bench", TurnoutID: "t", EndpointID: "A", ObjectID: 4, LinearAddress: 10, CreatedAddress: 10, Revision: 1, Active: true}
	s.ResetCommands()
	if changed, err := d.PrepareTurnoutBinding(context.Background(), b); err != nil || changed {
		t.Fatal(changed, err)
	}
	if current := d.BasicAccessorySynchronization(10); current.Ready || current.Generation <= old.Generation {
		t.Fatal("metadata restored initialization", current)
	}
	if observed, err := d.QueryBasicAccessory(context.Background(), 10); err != nil || observed.HasKnownPosition() {
		t.Fatal(observed, err)
	}
	for _, wire := range s.Commands() {
		if wire == "<T 4 0>" || wire == "<T 4 1>" || wire == "<T 4>" {
			t.Fatal("recovery moved/deleted the output", wire)
		}
	}
	if err := d.InitializeBasicAccessory(context.Background(), command); err != nil {
		t.Fatal(err)
	}
	if !d.BasicAccessorySynchronization(10).Ready {
		t.Fatal("explicit initialization did not recover readiness")
	}
}

func TestDeclaredPowerPulseAndIdentityInvalidateReadyEpoch(t *testing.T) {
	for _, frame := range []string{"<p0 MAIN><p1 MAIN>", "<iDCC-EX V-5.6.6 / MEGA>"} {
		t.Run(frame, func(t *testing.T) {
			d, s, _ := preparedTurnoutDriver(t)
			if err := d.InitializeBasicAccessory(context.Background(), station.AccessoryCommand{Address: 10, Position: station.AccessoryPosition1}); err != nil {
				t.Fatal(err)
			}
			<-d.AccessoryStateEvents()
			before := d.BasicAccessorySynchronization(10)
			s.SendFrame(frame)
			eventually(t, time.Second, "initialization invalidated", func() bool {
				state := d.BasicAccessorySynchronization(10)
				return !state.Ready && state.BindingGeneration > before.BindingGeneration
			})
			select {
			case event := <-d.AccessoryStateEvents():
				if !event.InvalidateAll || !d.AccessoryStateEventCurrent(event) {
					t.Fatal(event)
				}
			case <-time.After(time.Second):
				t.Fatal("runtime invalidation missing")
			}
		})
	}
}

func TestDeclaredInvalidationCannotBeStarvedByFullReportQueue(t *testing.T) {
	d, s, _ := preparedTurnoutDriver(t)
	if err := d.InitializeBasicAccessory(context.Background(), station.AccessoryCommand{Address: 10, Position: station.AccessoryPosition1}); err != nil {
		t.Fatal(err)
	}
	old := <-d.AccessoryStateEvents()
	for i := 0; i < cap(d.accessoryEvents); i++ {
		d.publishAccessoryState(old)
	}
	s.SendFrame("<p0 MAIN>")
	eventually(t, time.Second, "power loss", func() bool { return !d.BasicAccessorySynchronization(10).Ready })
	found := false
	for len(d.accessoryEvents) > 0 {
		event := <-d.accessoryEvents
		if event.InvalidateAll {
			found = true
		} else if d.AccessoryStateEventCurrent(event) {
			t.Fatal("old queued report remained current")
		}
	}
	if !found {
		t.Fatal("full queue dropped the invalidation boundary")
	}
}

func TestDeclaredSensorRefreshOnExistingStreamDoesNotResetInitialization(t *testing.T) {
	d, s, _ := preparedTurnoutDriver(t)
	if err := d.InitializeBasicAccessory(context.Background(), station.AccessoryCommand{Address: 10, Position: station.AccessoryPosition1}); err != nil {
		t.Fatal(err)
	}
	before := d.BasicAccessorySynchronization(10)
	s.mu.Lock()
	discovery := s.discoveryRequests
	s.mu.Unlock()
	if err := d.RefreshFeedback(context.Background()); err != nil {
		t.Fatal(err)
	}
	eventually(t, time.Second, "sensor query", func() bool {
		for _, command := range s.Commands() {
			if command == "<Q>" {
				return true
			}
		}
		return false
	})
	s.mu.Lock()
	after := s.discoveryRequests
	s.mu.Unlock()
	if before != d.BasicAccessorySynchronization(10) || after != discovery {
		t.Fatal("read-only sensor refresh invalidated turnout initialization")
	}
}

func TestDeclaredInterruptedCreationNeverAcquiresOwnership(t *testing.T) {
	d, s := newDeclaredQueryDriver(t)
	bank := installTurnoutBank(s, map[int]TurnoutObject{})
	bank.mu.Lock()
	bank.disconnectAfterCreation = true
	bank.mu.Unlock()
	binding := model.DCCEXTurnoutBinding{StationIdentity: "bench", TurnoutID: "t", EndpointID: "A", ObjectID: 4, LinearAddress: 10, Revision: 1, Active: true}
	if err := d.SetTurnoutBindings([]model.DCCEXTurnoutBinding{binding}); err != nil {
		t.Fatal(err)
	}
	changed, err := d.PrepareTurnoutBinding(context.Background(), binding)
	if err == nil || changed {
		t.Fatal("ambiguous creation acquired ownership", changed, err)
	}
	bank.mu.Lock()
	object, exists := bank.objects[4]
	bank.mu.Unlock()
	if !exists || object.LinearAddress != 10 {
		t.Fatal("fixture did not create the object before disconnect", object)
	}
	eventually(t, time.Second, "reconnection after ambiguous creation", func() bool { return s.AcceptCount() >= 2 && d.BasicAccessoryQueriesSupported() })
	if _, err := d.PrepareTurnoutBinding(context.Background(), binding); !errors.Is(err, ErrTurnoutObjectConflict) {
		t.Fatal("unacknowledged object was adopted", err)
	}
	if d.BasicAccessorySynchronization(10).Ready {
		t.Fatal("unowned object became ready")
	}
	for _, command := range s.Commands() {
		if command == "<e>" || command == "<E>" || command == "<T 4>" || command == "<T 4 0>" || command == "<T 4 1>" {
			t.Fatal("reconciliation performed an output/EEPROM action", command)
		}
	}
}

func TestDeclaredInterruptedCommandIsNotReplayedAfterReconnection(t *testing.T) {
	d, s, bank := preparedTurnoutDriver(t)
	if err := d.InitializeBasicAccessory(context.Background(), station.AccessoryCommand{Address: 10, Position: station.AccessoryPosition1}); err != nil {
		t.Fatal(err)
	}
	s.ResetCommands()
	s.mu.Lock()
	s.onCommand = func(c net.Conn, command string) {
		bank.respond(c, command)
		if command == "<T 4 1>" {
			_ = c.Close()
		}
	}
	s.mu.Unlock()
	if err := d.SetBasicAccessory(context.Background(), station.AccessoryCommand{Address: 10, Position: station.AccessoryPosition2}); err == nil {
		t.Fatal("cut command was confirmed without terminal readback")
	}
	eventually(t, time.Second, "reconnection after output command", func() bool { return s.AcceptCount() >= 2 && d.BasicAccessoryQueriesSupported() })
	binding := model.DCCEXTurnoutBinding{StationIdentity: "bench", TurnoutID: "t", EndpointID: "A", ObjectID: 4, LinearAddress: 10, CreatedAddress: 10, Revision: 1, Active: true}
	if _, err := d.PrepareTurnoutBinding(context.Background(), binding); err != nil {
		t.Fatal(err)
	}
	observation, err := d.QueryBasicAccessory(context.Background(), 10)
	if err != nil || observation.HasKnownPosition() {
		t.Fatal("query restored interrupted command", observation, err)
	}
	count := 0
	for _, command := range s.Commands() {
		if command == "<T 4 1>" {
			count++
		}
	}
	if count != 1 {
		t.Fatal("interrupted command was replayed", s.Commands())
	}
}

func TestDeclaredPowerOffDoesNotWaitForSilentTurnoutRead(t *testing.T) {
	d, s := newDeclaredQueryDriver(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := d.ReadTurnoutObject(ctx, 4); done <- err }()
	eventually(t, time.Second, "silent read dispatched", func() bool { return len(s.Commands()) == 2 })
	safety, safetyCancel := context.WithTimeout(context.Background(), time.Second)
	defer safetyCancel()
	if err := d.SetTrackPower(safety, false); err != nil {
		t.Fatal("read delayed power off", err)
	}
	eventually(t, time.Second, "power off dispatched before query completion", func() bool {
		for _, command := range s.Commands() {
			if command == "<0>" {
				return true
			}
		}
		return false
	})
	select {
	case err := <-done:
		t.Fatal("silent query completed before cancellation", err)
	default:
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
