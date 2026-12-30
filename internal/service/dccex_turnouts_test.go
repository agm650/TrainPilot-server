package service

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/station/simulator"
	"github.com/agm650/TrainPilot-server/internal/store"
)

type declaredManagerFixture struct {
	*simulator.Simulator
	mu          sync.Mutex
	generation  uint64
	loaded      []model.DCCEXTurnoutBinding
	created     map[int]int
	calls       map[int]int
	failAddress int
}

func (d *declaredManagerFixture) ManagesDeclaredTurnouts() bool        { return true }
func (d *declaredManagerFixture) BasicAccessoryQueriesSupported() bool { return true }
func (d *declaredManagerFixture) FeedbackState() station.FeedbackState {
	d.mu.Lock()
	defer d.mu.Unlock()
	return station.FeedbackState{Source: "dccex", Generation: d.generation, Available: true}
}
func (d *declaredManagerFixture) ListTurnoutObjectIDs(context.Context) ([]int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	ids := []int{}
	for id := range d.created {
		ids = append(ids, id)
	}
	return ids, nil
}
func (d *declaredManagerFixture) SetTurnoutBindings(bindings []model.DCCEXTurnoutBinding) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.loaded = append([]model.DCCEXTurnoutBinding{}, bindings...)
	return nil
}
func (d *declaredManagerFixture) PrepareTurnoutBinding(ctx context.Context, b model.DCCEXTurnoutBinding) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls[b.ObjectID]++
	if b.LinearAddress == d.failAddress {
		return false, errors.New("fixture object conflict")
	}
	if previous, ok := d.created[b.ObjectID]; ok && previous == b.LinearAddress {
		return false, nil
	}
	d.created[b.ObjectID] = b.LinearAddress
	return true, nil
}

func waitDeclared(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("declared turnout condition did not become true")
}

func TestDeclaredManagerPreparesIndependentBindingsAndResumesAfterReconnect(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	layout := model.LayoutDefinition{Turnouts: []model.Turnout{model.NewSimpleTurnout("a", "A", 10, "straight", "straight"), model.NewSimpleTurnout("b", "B", 11, "straight", "straight")}}
	if err := db.ImportLayout(ctx, layout, true); err != nil {
		t.Fatal(err)
	}
	driver := &declaredManagerFixture{Simulator: simulator.New(), generation: 1, created: map[int]int{}, calls: map[int]int{}, failAddress: 10}
	defer driver.Close()
	r := NewRailwayService(db, driver, events.New())
	if err := r.ConfigureDCCEXTurnouts("bench"); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { defer close(done); r.runDeclaredTurnouts(ctx) }()
	defer func() { cancel(); <-done }()
	waitDeclared(t, func() bool {
		bindings, err := db.ListDCCEXTurnoutBindings(ctx, "bench")
		return err == nil && len(bindings) == 2 && bindings[1].CreatedAddress == 11
	})
	a, err := db.GetTurnout(ctx, "a")
	if err != nil || a.ReportedPosition != "" || a.ReportedStatus != station.AccessoryReportUnknown {
		t.Fatal(a, err)
	}
	driver.mu.Lock()
	driver.failAddress = 0
	driver.mu.Unlock()
	waitDeclared(t, func() bool {
		bindings, err := db.ListDCCEXTurnoutBindings(ctx, "bench")
		return err == nil && len(bindings) == 2 && bindings[0].CreatedAddress == 10
	})
	driver.mu.Lock()
	before := driver.calls[1]
	driver.generation++
	driver.mu.Unlock()
	waitDeclared(t, func() bool { driver.mu.Lock(); defer driver.mu.Unlock(); return driver.calls[1] > before })
	bindings, err := db.ListDCCEXTurnoutBindings(ctx, "bench")
	if err != nil || len(bindings) != 2 || bindings[0].ObjectID != 1 || bindings[1].ObjectID != 2 {
		t.Fatal(bindings, err)
	}
	for _, b := range bindings {
		state, err := db.GetTurnout(ctx, b.TurnoutID)
		if err != nil || state.ReportedStatus != station.AccessoryReportUnknown {
			t.Fatal(state, err)
		}
	}
}

func TestDeclaredManagerReconcilesChangedLayout(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	layout := model.LayoutDefinition{Turnouts: []model.Turnout{model.NewSimpleTurnout("a", "A", 10, "straight", "")}}
	if err := db.ImportLayout(ctx, layout, true); err != nil {
		t.Fatal(err)
	}
	driver := &declaredManagerFixture{Simulator: simulator.New(), generation: 1, created: map[int]int{}, calls: map[int]int{}}
	defer driver.Close()
	r := NewRailwayService(db, driver, events.New())
	if err := r.ConfigureDCCEXTurnouts("bench"); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { defer close(done); r.runDeclaredTurnouts(ctx) }()
	defer func() { cancel(); <-done }()
	waitDeclared(t, func() bool {
		b, e := db.ListDCCEXTurnoutBindings(ctx, "bench")
		return e == nil && len(b) == 1 && b[0].CreatedAddress == 10
	})
	layout.Turnouts[0] = model.NewSimpleTurnout("a", "A", 12, "straight", "")
	if err := db.ImportLayout(ctx, layout, true); err != nil {
		t.Fatal(err)
	}
	waitDeclared(t, func() bool {
		b, e := db.ListDCCEXTurnoutBindings(ctx, "bench")
		return e == nil && len(b) == 1 && b[0].ObjectID == 1 && b[0].Revision == 2 && b[0].CreatedAddress == 12
	})
}
