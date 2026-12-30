package service

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station/simulator"
	"github.com/agm650/TrainPilot-server/internal/store"
)

func TestRailwayListsAndMutations(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	db, err := store.Open(filepath.Join(t.TempDir(), "fixture.db"))
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	defer func() {
		cancel()
		_ = db.Close()
	}()
	if err := db.SeedDemo(ctx); err != nil {
		t.Fatal(err)
	}
	sim := simulator.New()
	if err := sim.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	bus := events.New()
	ch, unsubscribe := bus.Subscribe(4)
	defer unsubscribe()
	svc := NewRailwayService(db, sim, bus)
	svc.StartFeedback(ctx)

	if items, err := svc.Locomotives(ctx); err != nil || len(items) != 2 {
		t.Fatalf("locomotives len=%d err=%v", len(items), err)
	}
	if items, err := svc.Blocks(ctx); err != nil || len(items) != 3 {
		t.Fatalf("blocks len=%d err=%v", len(items), err)
	}
	if items, err := svc.Turnouts(ctx); err != nil || len(items) != 1 {
		t.Fatalf("turnouts len=%d err=%v", len(items), err)
	}

	viewer := model.User{Role: model.RoleViewer}
	dispatcher := model.User{Role: model.RoleDispatcher}
	if err := svc.SetTurnout(ctx, viewer, "turnout-1", "straight"); err == nil {
		t.Fatal("viewer changed turnout")
	}
	if err := svc.SetTurnout(ctx, dispatcher, "turnout-1", "invalid"); err == nil {
		t.Fatal("invalid turnout state accepted")
	}
	if err := svc.SetTurnout(ctx, dispatcher, "missing", "straight"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing turnout error=%v", err)
	}
	if err := sim.Close(); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetTurnout(ctx, dispatcher, "turnout-1", "diverging"); err == nil {
		t.Fatal("turnout command succeeded while station disconnected")
	}
	if err := sim.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetTurnout(ctx, dispatcher, "turnout-1", "diverging"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	var turnout model.Turnout
	for {
		turnout, err = db.GetTurnout(ctx, "turnout-1")
		if err == nil && turnout.DesiredState == "diverging" && turnout.ReportedState == "diverging" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("turnout=%+v err=%v", turnout, err)
		}
		time.Sleep(time.Millisecond)
	}
	seenStateChanged := false
	for i := 0; i < 3; i++ {
		if event := <-ch; event.Type == "turnout.state.changed" {
			seenStateChanged = true
		}
	}
	if !seenStateChanged {
		t.Fatal("turnout.state.changed event not published")
	}

	if err := svc.SetBlockFeedback(ctx, "missing", true); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing block error=%v", err)
	}
	if err := svc.SetBlockFeedback(ctx, "block-a", true); err != nil {
		t.Fatal(err)
	}
	blocks, err := svc.Blocks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, block := range blocks {
		if block.ID == "block-a" {
			found = block.Occupied
		}
	}
	if !found {
		t.Fatal("block-a was not marked occupied")
	}
	if event := <-ch; event.Type != "block.occupancy.changed" {
		t.Fatalf("event=%+v", event)
	}
}
