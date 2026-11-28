package store

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station"
)

func TestDCCEXBindingsPersistAndRemainLocal(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "bindings.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SeedDemo(ctx); err != nil {
		t.Fatal(err)
	}
	bindings, err := s.SyncDCCEXTurnoutBindings(ctx, "bench-a", []int{1, 2})
	if err != nil || len(bindings) != 1 {
		t.Fatal(bindings, err)
	}
	b := bindings[0]
	if b.ObjectID != 3 || b.CreatedAddress != 0 || b.Revision != 1 || !b.Active {
		t.Fatal(b)
	}
	if err := s.ConfirmDCCEXTurnoutDeclaration(ctx, b); err != nil {
		t.Fatal(err)
	}
	b.CreatedAddress = b.LinearAddress
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	again, err := s.SyncDCCEXTurnoutBindings(ctx, "bench-a", []int{1, 2, 3})
	if err != nil || !reflect.DeepEqual(again, []model.DCCEXTurnoutBinding{b}) {
		t.Fatal(again, err)
	}
	other, err := s.SyncDCCEXTurnoutBindings(ctx, "bench-b", []int{1, 2, 3})
	if err != nil || len(other) != 1 || other[0].ObjectID != 4 || other[0].CreatedAddress != 0 {
		t.Fatal(other, err)
	}
	turnout, err := s.GetTurnout(ctx, b.TurnoutID)
	if err != nil || turnout.ReportedPosition != "straight" {
		t.Fatal(turnout, err)
	}
}

func TestDCCEXBindingLeaseIsPreemptedByLayoutMutation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	layout := model.LayoutDefinition{Turnouts: []model.Turnout{model.NewSimpleTurnout("a", "A", 10, "straight", "")}}
	if err := s.ImportLayout(ctx, layout, true); err != nil {
		t.Fatal(err)
	}
	bindings, err := s.SyncDCCEXTurnoutBindings(ctx, "bench", nil)
	if err != nil {
		t.Fatal(err)
	}
	admitted := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- s.WithCurrentDCCEXTurnoutBinding(ctx, bindings[0], func(lease context.Context) error { close(admitted); <-lease.Done(); return lease.Err() })
	}()
	select {
	case <-admitted:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	layout.Turnouts[0] = model.NewSimpleTurnout("a", "A", 12, "straight", "")
	if err := s.ImportLayout(ctx, layout, true); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal("in-flight metadata operation survived mutation", err)
	}
	if err := s.ConfirmDCCEXTurnoutDeclaration(ctx, bindings[0]); !errors.Is(err, ErrConflict) {
		t.Fatal("retired definition acquired provenance", err)
	}
}

func TestDCCEXConfigurationLeaseSurvivesRuntimeObservation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.ImportLayout(ctx, model.LayoutDefinition{Turnouts: []model.Turnout{model.NewSimpleTurnout("a", "A", 10, "straight", "")}}, true); err != nil {
		t.Fatal(err)
	}
	bindings, err := s.SyncDCCEXTurnoutBindings(ctx, "bench", nil)
	if err != nil {
		t.Fatal(err)
	}
	admitted := make(chan context.Context, 1)
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- s.WithCurrentDCCEXTurnoutBinding(ctx, bindings[0], func(lease context.Context) error {
			admitted <- lease
			select {
			case <-release:
				return nil
			case <-lease.Done():
				return lease.Err()
			}
		})
	}()
	var active context.Context
	select {
	case active = <-admitted:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := s.SetTurnoutObservation(ctx, "a", "straight", station.AccessoryReportKnown, station.AccessoryReportStation); err != nil {
		t.Error(err)
	}
	if err := active.Err(); err != nil {
		t.Error("runtime feedback canceled metadata/configuration I/O", err)
	}
	if err := s.ValidateLayoutImport(ctx, model.LayoutDefinition{Turnouts: []model.Turnout{model.NewSimpleTurnout("a", "A", 10, "straight", "")}}, true); err != nil {
		t.Error(err)
	}
	if err := active.Err(); err != nil {
		t.Error("dry-run validation canceled hardware configuration I/O", err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Error(err)
	}
}

func TestDCCEXConfigurationLeaseWaitHonorsCancellation(t *testing.T) {
	var s Store
	release := s.lockTurnoutConfigurationMutation()
	defer release()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.WithTurnoutConfiguration(ctx, func(context.Context) error { t.Fatal("canceled lease was admitted"); return nil }); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestDCCEXCommandPreparationRejectsDefinitionReplacedAfterRead(t *testing.T) {
	ctx := context.Background()
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	expected := model.NewSimpleTurnout("a", "A", 10, "straight", "")
	if err := s.ImportLayout(ctx, model.LayoutDefinition{Turnouts: []model.Turnout{expected}}, true); err != nil {
		t.Fatal(err)
	}
	replacement := model.NewSimpleTurnout("a", "A", 12, "straight", "")
	if err := s.ImportLayout(ctx, model.LayoutDefinition{Turnouts: []model.Turnout{replacement}}, true); err != nil {
		t.Fatal(err)
	}
	if err := s.PrepareDCCEXTurnoutCommand(ctx, expected, "diverging"); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	current, err := s.GetTurnout(ctx, "a")
	if err != nil || current.Pending || current.DesiredPosition != "straight" {
		t.Fatal("obsolete command mutated new definition", current, err)
	}
}

func TestDCCEXBindingRevisionsRetirementAndStaleConfirmation(t *testing.T) {
	ctx := context.Background()
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	layout := model.LayoutDefinition{Turnouts: []model.Turnout{model.NewSimpleTurnout("a", "A", 10, "straight", ""), model.NewSimpleTurnout("b", "B", 11, "straight", "")}}
	if err := s.ImportLayout(ctx, layout, true); err != nil {
		t.Fatal(err)
	}
	first, err := s.SyncDCCEXTurnoutBindings(ctx, "bench", nil)
	if err != nil || len(first) != 2 {
		t.Fatal(first, err)
	}
	if err := s.ConfirmDCCEXTurnoutDeclaration(ctx, first[0]); err != nil {
		t.Fatal(err)
	}
	// A layout replacement changes the desired binding, not local ownership.
	layout.Turnouts[0] = model.NewSimpleTurnout("a", "A", 12, "straight", "")
	layout.Turnouts = layout.Turnouts[:1]
	if err := s.ImportLayout(ctx, layout, true); err != nil {
		t.Fatal(err)
	}
	if err := s.ConfirmDCCEXTurnoutDeclaration(ctx, first[0]); !errors.Is(err, ErrConflict) {
		t.Fatal("stale definition accepted", err)
	}
	second, err := s.SyncDCCEXTurnoutBindings(ctx, "bench", nil)
	if err != nil || len(second) != 1 || second[0].ObjectID != first[0].ObjectID || second[0].Revision != 2 || second[0].CreatedAddress != 10 || second[0].LinearAddress != 12 {
		t.Fatal(second, err)
	}
	if err := s.ConfirmDCCEXTurnoutDeclaration(ctx, first[0]); !errors.Is(err, ErrConflict) {
		t.Fatal("stale revision accepted", err)
	}
	all, err := s.ListDCCEXTurnoutBindings(ctx, "bench")
	if err != nil || len(all) != 2 || all[1].Active {
		t.Fatal(all, err)
	}
	layout.Turnouts = append(layout.Turnouts, model.NewSimpleTurnout("c", "C", 13, "straight", ""))
	if err := s.ImportLayout(ctx, layout, true); err != nil {
		t.Fatal(err)
	}
	third, err := s.SyncDCCEXTurnoutBindings(ctx, "bench", nil)
	if err != nil || len(third) != 2 || third[1].ObjectID <= first[1].ObjectID {
		t.Fatal("retired ID reused", third, err)
	}
}

func TestDCCEXBindingAllocationRollbackAndNoObservation(t *testing.T) {
	ctx := context.Background()
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.ImportLayout(ctx, model.LayoutDefinition{Turnouts: []model.Turnout{model.NewSimpleTurnout("a", "A", 1, "straight", ""), model.NewSimpleTurnout("b", "B", 2, "straight", "")}}, true); err != nil {
		t.Fatal(err)
	}
	reserved := make([]int, 0, model.MaxDCCEXTurnoutObjectID-1)
	for id := 2; id <= model.MaxDCCEXTurnoutObjectID; id++ {
		reserved = append(reserved, id)
	}
	if _, err := s.SyncDCCEXTurnoutBindings(ctx, "bench", reserved); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	all, err := s.ListDCCEXTurnoutBindings(ctx, "bench")
	if err != nil || len(all) != 0 {
		t.Fatal("partial allocation committed", all, err)
	}
	for _, identity := range []string{"", " bad"} {
		if _, err := s.SyncDCCEXTurnoutBindings(ctx, identity, nil); !errors.Is(err, ErrConflict) {
			t.Fatal(identity, err)
		}
	}
	bindings, err := s.SyncDCCEXTurnoutBindings(ctx, "bench", nil)
	if err != nil || len(bindings) != 2 {
		t.Fatal(bindings, err)
	}
	for _, b := range bindings {
		turnout, err := s.GetTurnout(ctx, b.TurnoutID)
		if err != nil || turnout.ReportedPosition != "" || b.CreatedAddress != 0 {
			t.Fatal("allocation fabricated state/ownership", turnout, b, err)
		}
	}
}
