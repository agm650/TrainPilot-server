package store

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/agm650/TrainPilot-server/internal/model"
)

func decoderLayout() model.LayoutDefinition {
	l := signalTestLayout()
	p := model.SNCFBAL3WithDarkProfile()
	d := model.ATtiny85TargetAProfile()
	s := testSignalDefinition()
	s.ProfileID = p.ID
	s.Endpoint.DecoderProfileID = d.ID
	s.Endpoint.AspectCodes = nil
	s.Endpoint.AspectBindings = map[model.SignalAspectID]string{"S": "STOP", "A": "WARNING", "VL": "CLEAR", "DARK": "DARK"}
	l.SignalProfiles = []model.SignalProfile{p}
	l.SignalDecoderProfiles = []model.SignalDecoderProfile{d}
	l.Signals = []model.SignalDefinition{s}
	v := model.EmptyLayoutPresentation()
	v.Signals = []model.LayoutSignalPosition{{SignalID: s.ID, X: 123, Y: 45, RotationDegrees: 90, Mirrored: true}}
	l.Presentation = &v
	return l
}

func TestSignalDecoderMigrationCloneAndPlacementPreservation(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "decoder.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	// Existing databases gain the table without changing inline endpoints.
	if err := db.ImportLayout(ctx, signalTestLayout(), true); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB.ExecContext(ctx, `DROP TABLE signal_decoder_profiles`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	l := decoderLayout()
	if err := db.ImportLayout(ctx, l, true); err != nil {
		t.Fatal(err)
	}
	d := l.SignalDecoderProfiles[0]
	d.AspectCodes["STOP"] = 20
	if err := db.SetSignalDecoderProfile(ctx, d); !errors.Is(err, ErrConflict) {
		t.Fatal("used mapping edited", err)
	}
	if err := db.DeleteSignalDecoderProfile(ctx, d.ID); !errors.Is(err, ErrConflict) {
		t.Fatal("used profile deleted", err)
	}
	if err := db.ImportLayout(ctx, l, true); !errors.Is(err, ErrConflict) {
		t.Fatal("replacement bypassed immutability", err)
	}
	d.ID = "CLONED_TARGET"
	if err := db.SetSignalDecoderProfile(ctx, d); err != nil {
		t.Fatal(err)
	}
	s, err := db.Signal(ctx, "s1")
	if err != nil {
		t.Fatal(err)
	}
	placement := s.Placement
	s.Endpoint.DecoderProfileID = d.ID
	s.Endpoint.AspectCodes = nil
	logical := l.SignalProfiles[0]
	logical.ID = "CLONED_LOGICAL_PROFILE"
	if err := db.SetSignalProfile(ctx, logical); err != nil {
		t.Fatal(err)
	}
	s.ProfileID = logical.ID
	if err := db.SetSignal(ctx, s); err != nil {
		t.Fatal(err)
	}
	view, err := db.GetLayoutPresentation(ctx)
	if err != nil || !reflect.DeepEqual(view.Signals, l.Presentation.Signals) {
		t.Fatal("cloning lost symbol", view, err)
	}
	db.Close()
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s, err = db.Signal(ctx, "s1")
	if err != nil || s.Endpoint.AspectCodes["S"] != 20 || s.Placement != placement {
		t.Fatal(s, err)
	}
	if _, err := model.NormalizeSignalDefinition(s, logical); err != nil {
		t.Fatal(err)
	}
	// Legacy inline mappings still work after migration.
	s.Endpoint.DecoderProfileID = ""
	s.Endpoint.AspectBindings = nil
	if err := db.SetSignal(ctx, s); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteSignalDecoderProfile(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
}

func TestSignalDecoderInvalidImportRollsBack(t *testing.T) {
	ctx := context.Background()
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.ImportLayout(ctx, decoderLayout(), true); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"missing", "duplicate-address", "override", "missing-function"} {
		t.Run(kind, func(t *testing.T) {
			l := decoderLayout()
			switch kind {
			case "missing":
				l.SignalDecoderProfiles = nil
			case "duplicate-address":
				s := l.Signals[0]
				s.ID = "duplicate"
				l.Signals = append(l.Signals, s)
			case "override":
				l.Signals[0].Endpoint.AspectCodes = map[model.SignalAspectID]int{"S": 9}
			case "missing-function":
				l.Signals[0].Endpoint.AspectBindings["S"] = "unknown"
			}
			if err := db.ImportLayout(ctx, l, true); err == nil {
				t.Fatal("invalid import accepted")
			}
			s, err := db.Signal(ctx, "s1")
			if err != nil || s.Endpoint.AspectCodes["S"] != 0 {
				t.Fatal("rollback lost mapping", s, err)
			}
		})
	}
}
