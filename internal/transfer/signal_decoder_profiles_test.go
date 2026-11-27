package transfer

import (
	"context"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/model"
)

func TestDecoderArchiveRoundTripAndVersionGuards(t *testing.T) {
	ctx := context.Background()
	l := signallingLayout()
	d := model.ATtiny85TargetAProfile()
	l.SignalDecoderProfiles = []model.SignalDecoderProfile{d}
	l.Signals[0].Endpoint.DecoderProfileID = d.ID
	l.Signals[0].Endpoint.AspectCodes = nil
	l.Signals[0].Endpoint.AspectBindings = map[model.SignalAspectID]string{"halt": "STOP", "warn": "WARNING", "run": "CLEAR"}
	data, err := BuildLayoutArchive(time.Now(), l)
	if err != nil {
		t.Fatal(err)
	}
	if archiveManifest(t, data).Version != LayoutFormatVersion {
		t.Fatal("wrong format")
	}
	db := openArchiveStore(t)
	svc := New(db, events.New(), clock.Real{})
	if err := svc.ImportLayout(ctx, model.User{Role: model.RoleAdministrator}, data, true); err != nil {
		t.Fatal(err)
	}
	result, err := svc.ExportLayout(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var decoded LayoutDocument
	if err := readArchive(result, "layout", "layout.json", &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Layout.SignalDecoderProfiles) != 1 || decoded.Layout.Signals[0].Endpoint.AspectCodes["run"] != 1 {
		t.Fatal(decoded)
	}
	for _, version := range []int{7, 8, 9} {
		old, err := writeArchive(Manifest{Format: FormatID, Version: version, PackageType: "layout", CreatedAt: time.Now()}, "layout.json", LayoutDocument{Layout: l})
		if err != nil {
			t.Fatal(err)
		}
		if err := svc.ImportLayout(ctx, model.User{Role: model.RoleAdministrator}, old, true); err == nil {
			t.Fatal("new fields accepted in old format", version)
		}
	}
}
