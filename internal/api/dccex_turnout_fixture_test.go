package api

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/station/dccex"
)

// A fixed two-output bank: no physical transport, provisioning or implicit
// server initialization. Native initialization here is test fixture setup only.
func newAPIDeclaredDCCEX(t *testing.T) station.CommandStation {
	driver, _ := newAPIDeclaredDCCEXPeer(t)
	return driver
}

func newAPIDeclaredDCCEXPeer(t *testing.T) (*dccex.Driver, func(string)) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	accepted := make(chan net.Conn, 1)
	var writes sync.Mutex
	go func() {
		connection, err := listener.Accept()
		if err != nil {
			return
		}
		defer connection.Close()
		accepted <- connection
		positions := map[int]int{20: 0, 21: 0}
		scanner := bufio.NewScanner(connection)
		for scanner.Scan() {
			fields := strings.Fields(strings.Trim(scanner.Text(), "<>"))
			if len(fields) == 0 {
				continue
			}
			response := ""
			if fields[0] == "s" {
				response = "<iDCC-EX V-5.6.6 / MEGA><p1 MAIN>"
			} else if len(fields) >= 2 {
				id, _ := strconv.Atoi(fields[1])
				value, ok := positions[id]
				if fields[0] == "JT" && ok {
					state := "C"
					if value == 1 {
						state = "T"
					}
					response = fmt.Sprintf("<jT %d %s \"fixture\">", id, state)
				} else if fields[0] == "T" && len(fields) == 3 && ok {
					if fields[2] == "X" {
						response = fmt.Sprintf("<H %d DCC %d %d %d>", id, (id-1)/4+1, (id-1)%4, value)
					} else if target, err := strconv.Atoi(fields[2]); err == nil && (target == 0 || target == 1) {
						positions[id] = target
						if target != value {
							response = fmt.Sprintf("<H %d %d>", id, target)
						}
					}
				}
			}
			if response != "" {
				writes.Lock()
				_, err := connection.Write([]byte(response))
				writes.Unlock()
				if err != nil {
					return
				}
			}
		}
	}()
	driver, err := dccex.NewTCPWithTurnoutMode(listener.Addr().String(), station.DefaultOfflineAfter, station.AccessoryControlDeclared)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = driver.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := driver.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	for !driver.BasicAccessoryQueriesSupported() {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(time.Millisecond):
		}
	}
	bindings := []model.DCCEXTurnoutBinding{}
	for i, id := range []int{20, 21} {
		bindings = append(bindings, model.DCCEXTurnoutBinding{StationIdentity: "fixture", TurnoutID: "triple", EndpointID: []string{"A", "B"}[i], ObjectID: id, LinearAddress: id, CreatedAddress: id, Revision: 1, Active: true})
	}
	if err := driver.SetTurnoutBindings(bindings); err != nil {
		t.Fatal(err)
	}
	for _, b := range bindings {
		if _, err := driver.PrepareTurnoutBinding(ctx, b); err != nil {
			t.Fatal(err)
		}
		if err := driver.InitializeBasicAccessory(ctx, station.AccessoryCommand{Address: b.LinearAddress, Position: station.AccessoryPosition1}); err != nil {
			t.Fatal(err)
		}
	}
	connection := <-accepted
	return driver, func(frame string) {
		t.Helper()
		writes.Lock()
		defer writes.Unlock()
		if _, err := connection.Write([]byte(frame)); err != nil {
			t.Fatal(err)
		}
	}
}
