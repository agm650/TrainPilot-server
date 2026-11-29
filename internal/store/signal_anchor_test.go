package store

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/presentation"
)

func anchoredStoreLayout() model.LayoutDefinition {
	l := signalTestLayout()
	l.SignalProfiles = []model.SignalProfile{model.SNCFBAL3Profile()}
	l.Signals = []model.SignalDefinition{testSignalDefinition()}
	p := model.EmptyLayoutPresentation()
	p.Nodes = []model.LayoutNodePosition{{NodeID: "a"}, {NodeID: "b", X: 100}}
	p.TrackSections = []model.LayoutTrackPath{{TrackSectionID: "ab", Segments: []model.LayoutTrackSegment{{Type: "line", To: &model.LayoutPoint{X: 100}}}}}
	p.Signals = []model.LayoutSignalPosition{{SignalID: "s1", X: 999, Y: 999, Anchor: &model.LayoutSignalAnchor{Kind: "track-section", TrackSectionID: "ab", PositionRatio: .35, LateralOffset: 12}}}
	l.Presentation = &p
	return l
}

func TestSignalAnchorPersistsResolvesAndFollowsLogicalDirection(t *testing.T) {
	ctx := context.Background()
	file := filepath.Join(t.TempDir(), "anchor.db")
	db, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.ImportLayout(ctx, anchoredStoreLayout(), true); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	d, err := db.LayoutPresentationDefinition(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if d.Signals[0].Anchor == nil || d.Signals[0].X != 35 || d.Signals[0].Y != 12 || d.TopologyRevision == "" || d.SignallingRevision == "" {
		t.Fatal(d)
	}
	originalETag := presentation.ETag(d)
	p := d.LayoutPresentation
	p.Nodes[1].X = 200
	p.TrackSections[0].Segments[0].To = &model.LayoutPoint{X: 200}
	moved, changed, err := db.UpdateLayoutPresentation(ctx, p, originalETag)
	if err != nil || !changed || moved.Signals[0].X != 70 || moved.TopologyRevision != d.TopologyRevision || moved.SignallingRevision != d.SignallingRevision {
		t.Fatal(moved, changed, err)
	}
	if _, _, err := db.UpdateLayoutPresentation(ctx, p, originalETag); !errors.Is(err, ErrPresentationRevisionConflict) {
		t.Fatal("stale drawing accepted", err)
	}
	signal, err := db.Signal(ctx, "s1")
	if err != nil {
		t.Fatal(err)
	}
	signal.Placement.EntryNodeID = "b"
	if err := db.SetSignal(ctx, signal); err != nil {
		t.Fatal(err)
	}
	reversed, err := db.LayoutPresentationDefinition(ctx)
	if err != nil || reversed.Signals[0].RotationDegrees != 180 || reversed.Signals[0].X != 70 || reversed.Signals[0].Y != 12 {
		t.Fatal(reversed, err)
	}
	if _, _, err := db.UpdateLayoutPresentation(ctx, p, presentation.ETag(moved)); !errors.Is(err, ErrPresentationRevisionConflict) {
		t.Fatal("stale logical context accepted", err)
	}
	invalid := reversed.LayoutPresentation
	invalid.TrackSections = nil
	if _, _, err := db.UpdateLayoutPresentation(ctx, invalid, presentation.ETag(reversed)); !errors.Is(err, model.ErrInvalidLayoutPresentation) {
		t.Fatal("anchored path removal accepted", err)
	}
	after, _ := db.LayoutPresentationDefinition(ctx)
	if presentation.ETag(after) != presentation.ETag(reversed) {
		t.Fatal("invalid drawing changed published state")
	}
}

func TestSignalAnchorPresentationCASSerializesConcurrentEditors(t *testing.T) {
	ctx := context.Background()
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.ImportLayout(ctx, anchoredStoreLayout(), true); err != nil {
		t.Fatal(err)
	}
	d, err := db.LayoutPresentationDefinition(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, grid := range []float64{25, 30} {
		wg.Add(1)
		go func(grid float64) {
			defer wg.Done()
			p := d.LayoutPresentation
			p.GridSpacing = grid
			_, _, err := db.UpdateLayoutPresentation(ctx, p, presentation.ETag(d))
			results <- err
		}(grid)
	}
	wg.Wait()
	close(results)
	success, conflict := 0, 0
	for err := range results {
		if err == nil {
			success++
		} else if errors.Is(err, ErrPresentationRevisionConflict) {
			conflict++
		} else {
			t.Fatal(err)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatal(success, conflict)
	}
}

func TestSignalAnchorSectionDeletionPlanAndReferenceRollback(t *testing.T) {
	ctx := context.Background()
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	l := anchoredStoreLayout()
	owned := model.SNCFBAL3Profile()
	owned.ID = model.SignalInstanceProfileID("s1")
	owned.OwnerSignalID = "s1"
	l.SignalProfiles = append(l.SignalProfiles, owned)
	l.Signals[0].ProfileID = owned.ID
	second := testSignalDefinition()
	second.ID = "s2"
	second.Placement = model.SignalPlacement{TrackSectionID: "bc", EntryNodeID: "b"}
	second.ProtectedBlockID = "block-b"
	second.Endpoint.LinearAddress = 2
	l.Signals = append(l.Signals, second)
	if err := db.ImportLayout(ctx, l, true); err != nil {
		t.Fatal(err)
	}
	l.TrackSections = l.TrackSections[1:]
	l.TopologyNodes = l.TopologyNodes[1:]
	l.Blocks = l.Blocks[1:]
	p := model.EmptyLayoutPresentation()
	p.Signals = l.Presentation.Signals
	l.Presentation = &p
	plan, err := db.PlanLayoutImport(ctx, l, true, 16)
	if err != nil || len(plan.Effects.DeletedSignalIDs) != 1 || plan.Effects.DeletedSignalIDs[0] != "s1" || len(plan.Retiring) != 1 || plan.Retiring[0].Endpoint.LinearAddress != 1 {
		t.Fatal(plan, err)
	}
	if _, err := db.Signal(ctx, "s1"); err != nil {
		t.Fatal("preflight deleted a signal", err)
	}
	bad := l
	bad.Signals = append([]model.SignalDefinition{}, l.Signals...)
	bad.Signals[1].Downstream = model.SignalDownstream{Kind: model.SignalDownstreamSignal, SignalID: "s1"}
	if err := db.ImportLayout(ctx, bad, true); err == nil {
		t.Fatal("dangling downstream silently repaired")
	}
	if _, err := db.Signal(ctx, "s1"); err != nil {
		t.Fatal("failed deletion changed layout", err)
	}
	bad = l
	bad.Signals = append([]model.SignalDefinition{}, l.Signals...)
	newSignal := bad.Signals[0]
	newSignal.ID = "new"
	newSignal.Endpoint.LinearAddress = 3
	newSignal.ProfileID = model.SignalProfileSNCFBAL3
	bad.Signals = append(bad.Signals, newSignal)
	if err := db.ImportLayout(ctx, bad, true); err == nil {
		t.Fatal("new invalid placement silently deleted")
	}
	if err := db.ImportLayout(ctx, l, true); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Signal(ctx, "s1"); !errors.Is(err, ErrNotFound) {
		t.Fatal("section signal retained", err)
	}
	if _, err := db.SignalProfile(ctx, owned.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("owned profile retained", err)
	}
	view, _ := db.GetLayoutPresentation(ctx)
	if len(view.Signals) != 0 {
		t.Fatal("deleted symbol retained")
	}
}

func TestSignalAnchorExplicitReassignmentSurvivesSectionDeletion(t *testing.T) {
	ctx := context.Background()
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	l := anchoredStoreLayout()
	if err := db.ImportLayout(ctx, l, true); err != nil {
		t.Fatal(err)
	}
	l.TrackSections = l.TrackSections[1:]
	l.TopologyNodes = l.TopologyNodes[1:]
	l.Blocks = l.Blocks[1:]
	l.Signals[0].Placement = model.SignalPlacement{TrackSectionID: "bc", EntryNodeID: "b"}
	l.Signals[0].ProtectedBlockID = "block-b"
	p := model.EmptyLayoutPresentation()
	p.Nodes = []model.LayoutNodePosition{{NodeID: "b"}, {NodeID: "c", X: 200}}
	p.TrackSections = []model.LayoutTrackPath{{TrackSectionID: "bc", Segments: []model.LayoutTrackSegment{{Type: "line", To: &model.LayoutPoint{X: 200}}}}}
	p.Signals = []model.LayoutSignalPosition{{SignalID: "s1", Anchor: &model.LayoutSignalAnchor{Kind: "track-section", TrackSectionID: "bc", PositionRatio: .5}}}
	l.Presentation = &p
	plan, err := db.PlanLayoutImport(ctx, l, true, 16)
	if err != nil || len(plan.Effects.DeletedSignalIDs) != 0 {
		t.Fatal(plan, err)
	}
	if err := db.ImportLayout(ctx, l, true); err != nil {
		t.Fatal(err)
	}
	signal, err := db.Signal(ctx, "s1")
	if err != nil || signal.Placement.TrackSectionID != "bc" {
		t.Fatal(signal, err)
	}
	view, err := db.GetLayoutPresentation(ctx)
	if err != nil || view.Signals[0].X != 100 || view.Signals[0].Anchor.TrackSectionID != "bc" {
		t.Fatal(view, err)
	}
}
