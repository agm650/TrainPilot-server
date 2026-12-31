package transfer

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/store"
)

func FuzzArchiveImports(f *testing.F) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	layout, err := BuildLayoutArchive(at, model.LayoutDefinition{})
	if err != nil {
		f.Fatal(err)
	}
	rolling, err := BuildRollingStockArchive(at, []model.Locomotive{{ID: "fuzz", Name: "Fuzz locomotive", DCCAddress: 3, AddressKind: "short", SpeedSteps: 128}})
	if err != nil {
		f.Fatal(err)
	}
	for _, seed := range []struct {
		data   []byte
		layout bool
	}{{layout, true}, {rolling, false}, {nil, true}, {[]byte("PK"), false}, {layout[:len(layout)/2], true}, {rolling[:len(rolling)/2], false}} {
		f.Add(seed.data, seed.layout)
	}
	f.Fuzz(func(t *testing.T, data []byte, isLayout bool) {
		// Bound campaign resources; declared ZIP expansion is still checked by
		// production MaxEntrySize. Larger archive boundaries have ordinary tests.
		if len(data) > 1<<20 {
			t.Skip()
		}
		db, err := store.Open(filepath.Join(t.TempDir(), "import.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		ctx := context.Background()
		if err := db.SeedDemo(ctx); err != nil {
			t.Fatal(err)
		}
		svc := New(db, events.New(), clock.NewFake(at))
		state := func() string {
			layout, err := db.ExportLayout(ctx)
			if err != nil {
				t.Fatal(err)
			}
			locos, err := db.ListLocomotives(ctx)
			if err != nil {
				t.Fatal(err)
			}
			b, err := json.Marshal(struct {
				Layout      model.LayoutDefinition
				Locomotives []model.Locomotive
			}{layout, locos})
			if err != nil {
				t.Fatal(err)
			}
			return string(b)
		}
		before := state()
		admin := model.User{ID: "fuzz-admin", Role: model.RoleAdministrator}
		if isLayout {
			_, err = svc.ValidateLayout(ctx, admin, data, true)
		} else {
			err = svc.ImportRollingStock(ctx, admin, data, true)
		}
		if (isLayout || err != nil) && before != state() {
			t.Fatal("validation or rejected import changed persistent business state")
		}
		var count int
		if err := db.DB.QueryRowContext(ctx, "SELECT count(*) FROM pragma_foreign_key_check").Scan(&count); err != nil || count != 0 {
			t.Fatal("foreign key violation", count, err)
		}
	})
}
