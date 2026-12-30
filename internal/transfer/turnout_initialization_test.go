package transfer

import (
	"context"
	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/model/topologyfixture"
	"github.com/agm650/TrainPilot-server/internal/store"
	"path/filepath"
	"reflect"
	"testing"
)

func TestTurnoutInitializationArchiveRoundTrip(t *testing.T) {
	ctx := context.Background()
	source, err := store.Open(filepath.Join(t.TempDir(), "archive.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	l := topologyfixture.ThreeWay()
	seq := []model.TurnoutInitializationStep{{EndpointID: "A", Position: model.AccessoryPosition1, WaitAfterMS: 100}, {EndpointID: "B", Position: model.AccessoryPosition1}}
	l.Turnouts[0].InitializationSequence = seq
	if err := source.ImportLayout(ctx, l, true); err != nil {
		t.Fatal(err)
	}
	data, err := New(source, events.New(), clock.Real{}).ExportLayout(ctx)
	if err != nil {
		t.Fatal(err)
	}
	target, err := store.Open(filepath.Join(t.TempDir(), "archive.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	if err := New(target, events.New(), clock.Real{}).ImportLayout(ctx, model.User{Role: model.RoleAdministrator}, data, true); err != nil {
		t.Fatal(err)
	}
	out, err := target.GetTurnout(ctx, l.Turnouts[0].ID)
	if err != nil || !reflect.DeepEqual(out.InitializationSequence, seq) {
		t.Fatal(out, err)
	}
}
