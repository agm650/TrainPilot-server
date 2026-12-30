package transfer

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/store"
)

// Frozen feature-minimal documents complement the existing rich version-guard
// fixtures. Each supported manifest version must still decode, import and export.
func TestAllSupportedArchiveVersionsPreserveBaselineData(t *testing.T) {
	for _, kind := range []string{"layout", "rolling-stock"} {
		latest := FormatVersion
		if kind == "layout" {
			latest = LayoutFormatVersion
		}
		data, err := os.ReadFile("testdata/compatibility/" + kind + "-basic.json")
		if err != nil {
			t.Fatal(err)
		}
		for version := OldestVersion; version <= latest; version++ {
			t.Run(fmt.Sprintf("%s-v%d", kind, version), func(t *testing.T) {
				db, err := store.Open(filepath.Join(t.TempDir(), "archive.db"))
				if err != nil {
					t.Fatal(err)
				}
				defer db.Close()
				now := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
				s := New(db, events.New(), clock.NewFake(now))
				archive, err := writeArchive(Manifest{Format: FormatID, Version: version, PackageType: kind, CreatedAt: now}, kind+".json", json.RawMessage(data))
				if err != nil {
					t.Fatal(err)
				}
				admin := model.User{ID: "admin", Role: model.RoleAdministrator}
				ctx := context.Background()
				if kind == "layout" {
					if err := s.ImportLayout(ctx, admin, archive, true); err != nil {
						t.Fatal(err)
					}
					out, err := s.ExportLayout(ctx)
					if err != nil {
						t.Fatal(err)
					}
					var doc LayoutDocument
					if err := readArchive(out, kind, kind+".json", &doc); err != nil {
						t.Fatal(err)
					}
					if len(doc.Layout.Blocks) != 1 || doc.Layout.Blocks[0].ID != "baseline-block" || doc.Layout.Blocks[0].Name != "Baseline block" {
						t.Fatalf("layout data changed: %+v", doc.Layout.Blocks)
					}
				} else {
					if err := s.ImportRollingStock(ctx, admin, archive, true); err != nil {
						t.Fatal(err)
					}
					out, err := s.ExportRollingStock(ctx)
					if err != nil {
						t.Fatal(err)
					}
					var doc RollingStockDocument
					if err := readArchive(out, kind, kind+".json", &doc); err != nil {
						t.Fatal(err)
					}
					if len(doc.Locomotives) != 1 || doc.Locomotives[0].ID != "baseline-loco" || doc.Locomotives[0].DCCAddress != 42 {
						t.Fatalf("rolling stock changed: %+v", doc.Locomotives)
					}
				}
			})
		}
	}
}
