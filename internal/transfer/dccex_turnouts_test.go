package transfer

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/model/turnoutfixture"
	"github.com/agm650/TrainPilot-server/internal/store"
)

func TestLayoutArchiveNeverTransfersDCCEXOwnership(t *testing.T) {
	ctx := context.Background()
	source, err := store.Open(filepath.Join(t.TempDir(), "archive.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	if err := source.ImportLayout(ctx, model.LayoutDefinition{Turnouts: []model.Turnout{turnoutfixture.ThreeWay()}}, true); err != nil {
		t.Fatal(err)
	}
	bindings, err := source.SyncDCCEXTurnoutBindings(ctx, "bench", nil)
	if err != nil || len(bindings) != 2 {
		t.Fatal(bindings, err)
	}
	for _, b := range bindings {
		if err := source.ConfirmDCCEXTurnoutDeclaration(ctx, b); err != nil {
			t.Fatal(err)
		}
	}
	service := New(source, events.New(), clock.Real{})
	archive, err := service.ExportLayout(ctx)
	if err != nil {
		t.Fatal(err)
	}
	before, err := source.ListDCCEXTurnoutBindings(ctx, "bench")
	if err != nil {
		t.Fatal(err)
	}
	admin := model.User{ID: "admin", Role: model.RoleAdministrator}
	if err := service.ImportLayout(ctx, admin, archive, true); err != nil {
		t.Fatal(err)
	}
	after, err := source.SyncDCCEXTurnoutBindings(ctx, "bench", nil)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("local archive erased associations", before, after, err)
	}
	target, err := store.Open(filepath.Join(t.TempDir(), "archive.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	if err := New(target, events.New(), clock.Real{}).ImportLayout(ctx, admin, archive, true); err != nil {
		t.Fatal(err)
	}
	if got, err := target.ListDCCEXTurnoutBindings(ctx, "bench"); err != nil || len(got) != 0 {
		t.Fatal("archive transferred ownership", got, err)
	}
	fresh, err := target.SyncDCCEXTurnoutBindings(ctx, "bench", []int{1, 2})
	if err != nil || len(fresh) != 2 {
		t.Fatal(fresh, err)
	}
	for _, b := range fresh {
		if b.CreatedAddress != 0 || b.ObjectID <= 2 {
			t.Fatal("import adopted foreign objects", b)
		}
	}
}
