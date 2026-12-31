package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/observability"
	"github.com/agm650/TrainPilot-server/internal/station"
)

func TestSignalJournalRecordsCausalOccupancyAndRecovery(t *testing.T) {
	s, o, _, _ := automaticSignalFixture(t, false)
	s.SetMetrics(observability.New(":memory:"))
	observeAutomaticBlocks(t, o, 1, model.OccupancyFree, model.OccupancyFree, model.OccupancyFree)
	awaitAutomaticSignals(t, s, map[string]model.SignalAspectID{"a": "VL", "b": "VL", "c": "A"})
	observeAutomaticBlocks(t, o, 2, model.OccupancyFree, model.OccupancyOccupied, model.OccupancyFree)
	awaitAutomaticSignals(t, s, map[string]model.SignalAspectID{"a": "A", "b": "S", "c": "A"})
	journal, err := s.Journal("a")
	if err != nil {
		t.Fatal(err)
	}
	clear, warning := false, false
	var previous uint64
	for _, entry := range journal {
		if entry.Timestamp.IsZero() || entry.Sequence <= previous {
			t.Fatal("unordered journal", entry)
		}
		previous = entry.Sequence
		if entry.Kind == "commanded" && entry.Aspect == "VL" && entry.ProtectedOccupancy == model.OccupancyFree && entry.DownstreamOccupancy == model.OccupancyFree {
			clear = true
		}
		if entry.Kind == "commanded" && entry.Aspect == "A" && entry.DownstreamOccupancy == model.OccupancyOccupied {
			warning = true
		}
	}
	if !clear || !warning {
		t.Fatal("missing causal occupancy decisions", journal)
	}
	for _, status := range []station.Status{{Connectivity: station.Degraded, TrackPower: "unknown"}, {Connectivity: station.Online, TrackPower: "off"}} {
		s.ObserveStatus(status)
		journal, _ = s.Journal("a")
		last := journal[len(journal)-1]
		if last.Connectivity != status.Connectivity || last.TrackPower != status.TrackPower || last.State.CommandedAspect != nil || last.State.ReportedAspect != nil || last.State.Synchronized {
			t.Fatal("loss retained false confirmation", last)
		}
	}
	s.ObserveStatus(station.Status{Connectivity: station.Online, TrackPower: "on"})
	awaitAutomaticSignals(t, s, map[string]model.SignalAspectID{"a": "A", "b": "S", "c": "A"})
}

func TestSignalJournalRecordsRouteConflict(t *testing.T) {
	s, _ := manualRoutedSignalFixture(t, false)
	ctx := context.Background()
	if err := s.coordinator.MutateRouting(func() error { return sqliteFixtureRepository(s.store).ReserveRoute(ctx, "forward", "owner") }); err != nil {
		t.Fatal(err)
	}
	if err := s.coordinator.MutateRouting(func() error { return sqliteFixtureRepository(s.store).ActivateRoute(ctx, "forward", "owner") }); err != nil {
		t.Fatal(err)
	}
	s.notify()
	awaitSignal(t, s, func(v model.SignalState) bool { return v.Synchronized && !v.Pending })
	if err := s.CommandAspect(ctx, signalDispatcher, "s1", "VL"); err != nil {
		t.Fatal(err)
	}
	// Fault injection bypasses normal atomic route admission to verify the
	// runtime remains restrictive if an inconsistent active state is observed.
	if _, err := sqliteFixtureRepository(s.store).DB.ExecContext(ctx, `UPDATE routes SET state='active',reserved_by_session='other' WHERE id='reverse'`); err != nil {
		t.Fatal(err)
	}
	s.notify()
	awaitSignal(t, s, func(v model.SignalState) bool {
		return v.CommandedAspect != nil && *v.CommandedAspect == "S" && !v.Pending && v.InhibitedReason == "route_conflict"
	})
	journal, err := s.Journal("s1")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, entry := range journal {
		if entry.Reason == "route_conflict" && entry.RouteID == "forward" && entry.State.DesiredAspect == "S" {
			found = true
		}
	}
	if !found {
		t.Fatal("route conflict cause missing", journal)
	}
}

func TestSignalJournalSanitizesTransportErrors(t *testing.T) {
	db, sim, bus := signalServiceFixture(t)
	o := signalOccupancyFixture(t, db, bus)
	signalObserveBlock(t, o, model.OccupancyFree, 1)
	_ = sim.SetTrackPower(context.Background(), true)
	driver := &signalOpeningDriver{Simulator: sim, fail: true}
	s := NewSignalService(db, driver, bus, o)
	if err := s.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	awaitSignal(t, s, func(v model.SignalState) bool { return v.CommandedAspect != nil && !v.Pending })
	if s.CommandAspect(context.Background(), signalDispatcher, "s1", "VL") == nil {
		t.Fatal("transport failure accepted")
	}
	journal, err := s.Journal("s1")
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(journal)
	if err != nil || strings.Contains(string(data), "secret") {
		t.Fatal("private transport error leaked", string(data), err)
	}
	found := false
	for _, entry := range journal {
		found = found || entry.Kind == "command_failed" && entry.Reason == "command_failed"
	}
	if !found {
		t.Fatal("command failure not journaled")
	}
}

func TestSignalJournalIsBoundedOwnedAndRetainedAcrossReload(t *testing.T) {
	s, _, _, _ := automaticSignalFixture(t, false)
	s.mu.Lock()
	r := s.entries["a"]
	for range SignalJournalCapacity * 3 {
		r.state.CalculationRevision++
		s.publishStateLocked(r)
	}
	s.mu.Unlock()
	journal, err := s.Journal("a")
	if err != nil || len(journal) != SignalJournalCapacity {
		t.Fatal(len(journal), err)
	}
	seq := journal[len(journal)-1].Sequence
	if journal[len(journal)-1].State.CommandedAspect == nil {
		t.Fatal("missing stop")
	}
	*journal[len(journal)-1].State.CommandedAspect = "modified"
	again, _ := s.Journal("a")
	if *again[len(again)-1].State.CommandedAspect == "modified" {
		t.Fatal("journal aliases runtime")
	}
	if err := s.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	again, _ = s.Journal("a")
	retained := false
	for _, entry := range again {
		retained = retained || entry.Sequence == seq
	}
	if !retained {
		t.Fatal("configuration reload lost journal window")
	}
	if err := sqliteFixtureRepository(s.store).ReplaceSignalDefinitions(context.Background(), nil, nil, true); err != nil {
		t.Fatal(err)
	}
	if err := s.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Journal("a"); err == nil {
		t.Fatal("deleted signal retained journal")
	}
}
