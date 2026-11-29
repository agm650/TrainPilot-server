package transfer

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/store"
)

func anchorArchiveLayout() model.LayoutDefinition {
	l := signallingLayout()
	p := l.Presentation
	p.Nodes = []model.LayoutNodePosition{{NodeID: "a"}, {NodeID: "b", X: 200}}
	p.TrackSections = []model.LayoutTrackPath{{TrackSectionID: "ab", Segments: []model.LayoutTrackSegment{{Type: "line", To: &model.LayoutPoint{X: 200}}}}}
	p.Signals[0].Anchor = &model.LayoutSignalAnchor{Kind: "track-section", TrackSectionID: "ab", PositionRatio: .35, LateralOffset: 12}
	return l
}

func TestSignalAnchorArchiveRoundTripAndLegacyProtection(t *testing.T) {
	ctx := context.Background()
	l := anchorArchiveLayout()
	data, err := BuildLayoutArchive(time.Now(), l)
	if err != nil {
		t.Fatal(err)
	}
	db := openArchiveStore(t)
	svc := New(db, events.New(), clock.Real{})
	admin := model.User{Role: model.RoleAdministrator}
	if err := svc.ImportLayout(ctx, admin, data, true); err != nil {
		t.Fatal(err)
	}
	exported, err := svc.ExportLayout(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var doc LayoutDocument
	if err := readArchive(exported, "layout", "layout.json", &doc); err != nil || doc.formatVersion != 16 || doc.Layout.Presentation.Signals[0].Anchor == nil || doc.Layout.Presentation.Signals[0].X != 70 {
		t.Fatal(doc, err)
	}
	other := New(openArchiveStore(t), events.New(), clock.Real{})
	if err := other.ImportLayout(ctx, admin, exported, true); err != nil {
		t.Fatal(err)
	}
	legacyJSON, err := json.Marshal(LayoutDocument{Layout: signallingLayout()})
	if err != nil {
		t.Fatal(err)
	}
	var legacy map[string]any
	if err := json.Unmarshal(legacyJSON, &legacy); err != nil {
		t.Fatal(err)
	}
	symbol := legacy["layout"].(map[string]any)["presentation"].(map[string]any)["signals"].([]any)[0].(map[string]any)
	delete(symbol, "anchor")
	old, err := writeArchive(Manifest{Format: FormatID, Version: 15, PackageType: "layout", CreatedAt: time.Now()}, "layout.json", legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.ImportLayout(ctx, admin, old, true); !errors.Is(err, store.ErrSignalAnchorUpgradeRequired) {
		t.Fatal("old replace erased anchors", err)
	}
	if err := svc.ImportLayout(ctx, admin, old, false); !errors.Is(err, store.ErrSignalAnchorUpgradeRequired) {
		t.Fatal("old merge erased anchors", err)
	}
	validation, err := svc.ValidateLayout(ctx, admin, old, true)
	if err != nil || validation.Valid || validation.Errors[0].Code != "layout_signal_anchor_upgrade_required" {
		t.Fatal(validation, err)
	}
	if err := other.ImportLayout(ctx, admin, old, true); !errors.Is(err, store.ErrSignalAnchorUpgradeRequired) {
		t.Fatal(err)
	}
	fresh := New(openArchiveStore(t), events.New(), clock.Real{})
	if err := fresh.ImportLayout(ctx, admin, old, true); err != nil {
		t.Fatal("old free symbols not readable", err)
	}
	unrelated, err := writeArchive(Manifest{Format: FormatID, Version: 15, PackageType: "layout", CreatedAt: time.Now()}, "layout.json", LayoutDocument{Layout: model.LayoutDefinition{TopologyNodes: []model.TopologyNode{{ID: "isolated", Kind: model.TopologyNodeBoundary}}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.ImportLayout(ctx, admin, unrelated, false); err != nil {
		t.Fatal("unrelated legacy merge rejected", err)
	}
	after, _ := db.GetLayoutPresentation(ctx)
	if after.Signals[0].Anchor == nil {
		t.Fatal("unrelated merge detached anchor")
	}
	for _, tc := range []struct {
		name    string
		version int
		doc     any
	}{{"anchor-under-old-manifest", 15, LayoutDocument{Layout: l}}, {"missing-anchor-in-new-format", 16, legacy}} {
		t.Run(tc.name, func(t *testing.T) {
			bad, err := writeArchive(Manifest{Format: FormatID, Version: tc.version, PackageType: "layout", CreatedAt: time.Now()}, "layout.json", tc.doc)
			if err != nil {
				t.Fatal(err)
			}
			if err := readArchive(bad, "layout", "layout.json", &LayoutDocument{}); err == nil {
				t.Fatal("invalid anchor version accepted")
			}
		})
	}
}
