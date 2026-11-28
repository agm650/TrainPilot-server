package store

import (
	"context"
	"errors"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/model/topologyfixture"
	"reflect"
	"testing"
)

func TestTurnoutInitializationPersistsAndLegacyImportPreserves(t *testing.T) {
	ctx := context.Background()
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	l := topologyfixture.ThreeWay()
	seq := []model.TurnoutInitializationStep{{EndpointID: "A", Position: model.AccessoryPosition1}, {EndpointID: "B", Position: model.AccessoryPosition1}}
	l.Turnouts[0].InitializationSequence = seq
	if err := s.ImportLayout(ctx, l, true); err != nil {
		t.Fatal(err)
	}
	l.Turnouts[0].InitializationSequence = nil
	if err := s.ImportLayout(ctx, l, true); err != nil {
		t.Fatal(err)
	}
	t1, err := s.GetTurnout(ctx, l.Turnouts[0].ID)
	if err != nil || !reflect.DeepEqual(t1.InitializationSequence, seq) {
		t.Fatal(t1, err)
	}
	l.Turnouts[0].InitializationSequence = []model.TurnoutInitializationStep{}
	if err := s.ImportLayout(ctx, l, true); err != nil {
		t.Fatal(err)
	}
	t1, err = s.GetTurnout(ctx, t1.ID)
	if err != nil || len(t1.InitializationSequence) != 0 {
		t.Fatal(t1, err)
	}
}

func TestInitializationAndRouteReservationAreMutuallyExclusive(t *testing.T) {
	ctx := context.Background()
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.SeedDemo(ctx); err != nil {
		t.Fatal(err)
	}
	turnout, err := s.GetTurnout(ctx, "turnout-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.BeginTurnoutInitialization(ctx, turnout, "straight"); err != nil {
		t.Fatal(err)
	}
	if err := s.ReserveRoute(ctx, "route-main", "owner"); !errors.Is(err, ErrConflict) {
		t.Fatal("route reserved during initialization", err)
	}
}
