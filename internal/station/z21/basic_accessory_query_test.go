package z21

import (
	"bytes"
	"context"
	"github.com/agm650/TrainPilot-server/internal/station"
	"testing"
	"time"
)

func TestQueryBasicAccessoryDoesNotEnergizeOutput(t *testing.T) {
	server := newUDPServer(t)
	driver := newConnectedTestDriver(t, server, time.Millisecond)
	result := make(chan station.AccessoryStateEvent, 1)
	failure := make(chan error, 1)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	go func() { e, err := driver.QueryBasicAccessory(ctx, 5); result <- e; failure <- err }()
	request := server.next(t)
	if !bytes.Equal(request.data, turnoutInfoRequestPacket(4)) {
		t.Fatalf("unexpected physical command %x", request.data)
	}
	server.send(t, request.from, xbus(lanXGetTurnoutInfo, 0, 4, 2))
	e := <-result
	if err := <-failure; err != nil || e.Address != 5 || e.Position != station.AccessoryPosition2 || e.Quality != station.AccessoryReportStation {
		t.Fatal(e, err)
	}
	if packet, ok := server.nextWithin(20 * time.Millisecond); ok {
		t.Fatalf("query produced extra output %x", packet.data)
	}
}
