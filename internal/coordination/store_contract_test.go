package coordination_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/coordination"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/store"
)

func withCurrentBinding(c *coordination.Coordinator, s *store.Store, ctx context.Context, b model.DCCEXTurnoutBinding, use func(context.Context) error) error {
	return c.WithTurnoutConfiguration(ctx, func(lease context.Context) error {
		if err := s.ValidateCurrentDCCEXTurnoutBinding(lease, b); err != nil {
			return err
		}
		return use(lease)
	})
}

func TestRoutingMutationPreemptsOpeningLease(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.SeedDemo(context.Background()); err != nil {
		t.Fatal(err)
	}
	c := coordination.New()
	entered := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- c.WithRouting(context.Background(), func(ctx context.Context) error {
			if _, err := db.SignalRoutingSnapshot(ctx); err != nil {
				return err
			}
			close(entered)
			<-ctx.Done()
			return ctx.Err()
		})
	}()
	<-entered
	mutation := make(chan error, 1)
	go func() {
		mutation <- c.MutateRouting(func() error { return db.ReserveRoute(context.Background(), "route-a-b", "owner") })
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("opening not canceled")
		}
	case <-time.After(time.Second):
		t.Fatal("route mutation waited for obsolete opening")
	}
	select {
	case err := <-mutation:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("routing lease did not release")
	}
}

func TestDCCEXBindingLeaseIsPreemptedByLayoutMutation(t *testing.T) {
	c := coordination.New()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	s, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	layout := model.LayoutDefinition{Turnouts: []model.Turnout{model.NewSimpleTurnout("a", "A", 10, "straight", "")}}
	if err := c.MutateLayout(false, func() error { return s.ImportLayout(ctx, layout, true) }); err != nil {
		t.Fatal(err)
	}
	bindings, err := s.SyncDCCEXTurnoutBindings(ctx, "bench", nil)
	if err != nil {
		t.Fatal(err)
	}
	admitted := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- withCurrentBinding(c, s, ctx, bindings[0], func(lease context.Context) error { close(admitted); <-lease.Done(); return lease.Err() })
	}()
	select {
	case <-admitted:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	layout.Turnouts[0] = model.NewSimpleTurnout("a", "A", 12, "straight", "")
	if err := c.MutateLayout(false, func() error { return s.ImportLayout(ctx, layout, true) }); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal("in-flight metadata operation survived mutation", err)
	}
	if err := s.ConfirmDCCEXTurnoutDeclaration(ctx, bindings[0]); !errors.Is(err, store.ErrConflict) {
		t.Fatal("retired definition acquired provenance", err)
	}
}

func TestDCCEXConfigurationLeaseSurvivesRuntimeObservation(t *testing.T) {
	c := coordination.New()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	s, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := c.MutateLayout(false, func() error {
		return s.ImportLayout(ctx, model.LayoutDefinition{Turnouts: []model.Turnout{model.NewSimpleTurnout("a", "A", 10, "straight", "")}}, true)
	}); err != nil {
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
		done <- withCurrentBinding(c, s, ctx, bindings[0], func(lease context.Context) error {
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
	if err := c.MutateRouting(func() error {
		return s.SetTurnoutObservation(ctx, "a", "straight", station.AccessoryReportKnown, station.AccessoryReportStation)
	}); err != nil {
		t.Error(err)
	}
	if err := active.Err(); err != nil {
		t.Error("runtime feedback canceled metadata/configuration I/O", err)
	}
	if err := c.MutateLayout(true, func() error {
		return s.ValidateLayoutImport(ctx, model.LayoutDefinition{Turnouts: []model.Turnout{model.NewSimpleTurnout("a", "A", 10, "straight", "")}}, true)
	}); err != nil {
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
	s := coordination.New()
	release := s.LockTurnoutConfigurationMutation()
	defer release()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.WithTurnoutConfiguration(ctx, func(context.Context) error { t.Fatal("canceled lease was admitted"); return nil }); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
