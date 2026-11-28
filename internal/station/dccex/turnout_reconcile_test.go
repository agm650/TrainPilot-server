package dccex

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station"
)

type turnoutBank struct {
	mu                      sync.Mutex
	objects                 map[int]TurnoutObject
	refuseCreation          bool
	refuseControl           bool
	refuseObject            int
	disconnectAfterCreation bool
}

func installTurnoutBank(s *fakeTCPServer, objects map[int]TurnoutObject) *turnoutBank {
	bank := &turnoutBank{objects: objects}
	s.mu.Lock()
	s.onCommand = bank.respond
	s.mu.Unlock()
	return bank
}

func (b *turnoutBank) respond(c net.Conn, command string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	fields := strings.Fields(strings.Trim(command, "<>"))
	if len(fields) == 0 {
		return
	}
	write := func(text string) { _, _ = c.Write([]byte(text)) }
	if fields[0] == "s" {
		write("<iDCC-EX V-5.6.6 / MEGA><p1 MAIN>")
		return
	}
	if fields[0] == "JT" && len(fields) == 1 {
		ids := []int{}
		for id := range b.objects {
			ids = append(ids, id)
		}
		sort.Ints(ids)
		result := "<jT"
		for _, id := range ids {
			result += fmt.Sprintf(" %d", id)
		}
		write(result + ">")
		return
	}
	if len(fields) < 2 {
		return
	}
	id, _ := strconv.Atoi(fields[1])
	object, exists := b.objects[id]
	if fields[0] == "JT" {
		if !exists {
			write(fmt.Sprintf("<jT %d X>", id))
		} else {
			state := "T"
			if object.Position == "position1" {
				state = "C"
			}
			write(fmt.Sprintf("<jT %d %s \"bank\">", id, state))
		}
		return
	}
	if fields[0] != "T" {
		return
	}
	if len(fields) == 3 && (fields[2] == "0" || fields[2] == "1") {
		if (b.refuseControl && (b.refuseObject == 0 || b.refuseObject == id)) || !exists {
			write("<X>")
			return
		}
		position := station.AccessoryPosition1
		if fields[2] == "1" {
			position = station.AccessoryPosition2
		}
		changed := object.Position != position
		object.Position = position
		b.objects[id] = object
		if changed {
			write(fmt.Sprintf("<H %d %s>", id, fields[2]))
		}
		return
	}
	if len(fields) == 4 && fields[2] == "DCC" {
		if b.refuseCreation {
			write("<X>")
			return
		}
		address, _ := strconv.Atoi(fields[3])
		b.objects[id] = TurnoutObject{ID: id, Kind: "DCC", LinearAddress: address}
		if b.disconnectAfterCreation {
			_ = c.Close()
			return
		}
		write("<O>")
		return
	}
	if len(fields) == 3 && fields[2] == "X" {
		if !exists {
			write("<X>")
			return
		}
		if object.Kind != "DCC" {
			write(fmt.Sprintf("<H %d VPIN 100 0>", id))
			return
		}
		state := 1
		if object.Position == station.AccessoryPosition1 {
			state = 0
		}
		write(fmt.Sprintf("<H %d DCC %d %d %d>", id, (object.LinearAddress-1)/4+1, (object.LinearAddress-1)%4, state))
	}
}

func TestDeclaredReconciliationCreatesAndPreservesConformingObjects(t *testing.T) {
	d, s := newDeclaredQueryDriver(t)
	installTurnoutBank(s, map[int]TurnoutObject{99: {ID: 99, Kind: "DCC", LinearAddress: 77}})
	b := model.DCCEXTurnoutBinding{StationIdentity: "bench", TurnoutID: "t", EndpointID: "A", ObjectID: 4, LinearAddress: 10, Revision: 1, Active: true}
	if err := d.SetTurnoutBindings([]model.DCCEXTurnoutBinding{b}); err != nil {
		t.Fatal(err)
	}
	changed, err := d.PrepareTurnoutBinding(context.Background(), b)
	if err != nil || !changed {
		t.Fatal(changed, err)
	}
	b.CreatedAddress = 10
	s.ResetCommands()
	changed, err = d.PrepareTurnoutBinding(context.Background(), b)
	if err != nil || changed {
		t.Fatal(changed, err)
	}
	for _, command := range s.Commands() {
		if strings.Contains(command, " DCC ") || command == "<e>" || command == "<E>" {
			t.Fatal("conforming object rewritten", command)
		}
	}
	state, err := d.QueryBasicAccessory(context.Background(), 10)
	if err != nil || state.HasKnownPosition() {
		t.Fatal("metadata preparation initialized an output", state, err)
	}
}

func TestDeclaredReconciliationRefusesForeignOrIncompatibleObjects(t *testing.T) {
	for _, tc := range []struct {
		name, kind                    string
		actualAddress, createdAddress int
	}{
		{"foreign matching DCC", "DCC", 10, 0},
		{"owned incompatible type", "VPIN", 10, 10},
		{"owned unexpected address", "DCC", 11, 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, s := newDeclaredQueryDriver(t)
			bank := installTurnoutBank(s, map[int]TurnoutObject{4: {ID: 4, Kind: tc.kind, LinearAddress: tc.actualAddress}})
			b := model.DCCEXTurnoutBinding{StationIdentity: "bench", TurnoutID: "t", EndpointID: "A", ObjectID: 4, LinearAddress: 10, CreatedAddress: tc.createdAddress, Revision: 1, Active: true}
			if err := d.SetTurnoutBindings([]model.DCCEXTurnoutBinding{b}); err != nil {
				t.Fatal(err)
			}
			if _, err := d.PrepareTurnoutBinding(context.Background(), b); !errors.Is(err, ErrTurnoutObjectConflict) {
				t.Fatal(err)
			}
			bank.mu.Lock()
			actual := bank.objects[4]
			bank.mu.Unlock()
			if actual.Kind != tc.kind || actual.LinearAddress != tc.actualAddress {
				t.Fatal(actual)
			}
			if len(s.Commands()) != 2 {
				t.Fatal("conflict mutated central inventory", s.Commands())
			}
		})
	}
}

func TestDeclaredReconciliationCorrectsOnlyOwnedPreviousAddress(t *testing.T) {
	d, s := newDeclaredQueryDriver(t)
	bank := installTurnoutBank(s, map[int]TurnoutObject{4: {ID: 4, Kind: "DCC", LinearAddress: 10}})
	b := model.DCCEXTurnoutBinding{StationIdentity: "bench", TurnoutID: "t", EndpointID: "A", ObjectID: 4, LinearAddress: 12, CreatedAddress: 10, Revision: 2, Active: true}
	if err := d.SetTurnoutBindings([]model.DCCEXTurnoutBinding{b}); err != nil {
		t.Fatal(err)
	}
	if changed, err := d.PrepareTurnoutBinding(context.Background(), b); err != nil || !changed {
		t.Fatal(changed, err)
	}
	bank.mu.Lock()
	actual := bank.objects[4].LinearAddress
	bank.mu.Unlock()
	if actual != 12 {
		t.Fatal(actual)
	}
	for _, command := range s.Commands() {
		if strings.HasPrefix(command, "<a ") || command == "<T 4>" || command == "<T 4 0>" || command == "<T 4 1>" {
			t.Fatal("reconciliation moved or deleted an output", command)
		}
	}
}

func TestDeclaredReconciliationRejectsUnacknowledgedCreation(t *testing.T) {
	d, s := newDeclaredQueryDriver(t)
	bank := installTurnoutBank(s, map[int]TurnoutObject{})
	bank.mu.Lock()
	bank.refuseCreation = true
	bank.mu.Unlock()
	b := model.DCCEXTurnoutBinding{StationIdentity: "bench", TurnoutID: "t", EndpointID: "A", ObjectID: 4, LinearAddress: 10, Revision: 1, Active: true}
	if err := d.SetTurnoutBindings([]model.DCCEXTurnoutBinding{b}); err != nil {
		t.Fatal(err)
	}
	if changed, err := d.PrepareTurnoutBinding(context.Background(), b); err == nil || changed {
		t.Fatal(changed, err)
	}
	d.mu.Lock()
	prepared := d.turnoutBindings[10].verified
	d.mu.Unlock()
	if prepared {
		t.Fatal("refused creation was prepared")
	}
}

func TestDeclaredTurnoutDiagnosticCodesAreStable(t *testing.T) {
	d := &Driver{}
	for _, tc := range []struct {
		err  error
		code string
	}{
		{context.DeadlineExceeded, "timeout"}, {context.Canceled, "superseded"},
		{ErrTurnoutObjectConflict, "definition_conflict"}, {ErrTurnoutObjectMissing, "object_missing"},
		{ErrTurnoutQueryRefused, "station_refused"}, {ErrTurnoutProtocol, "invalid_response"},
		{ErrTurnoutBindingStale, "superseded"}, {station.ErrOffline, "offline"},
		{station.ErrUnsupported, "unsupported"}, {errors.New("unexpected"), "preparation_failed"},
	} {
		if got := d.DeclaredTurnoutErrorCode(fmt.Errorf("object context: %w", tc.err)); got != tc.code {
			t.Errorf("%v: %s != %s", tc.err, got, tc.code)
		}
	}
}
