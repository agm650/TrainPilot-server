package dccex

import (
	"context"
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
