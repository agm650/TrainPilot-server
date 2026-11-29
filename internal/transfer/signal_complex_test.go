package transfer

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/model"
)

func TestComplexSignalArchiveRoundTripAndVersionGuards(t *testing.T) {
	l := signallingLayout()
	p := model.Decorative9Profile()
	p.Targets = append(p.Targets, model.SignalTarget{ID: "second"})
	p.Lights[8].TargetID = "second"
	p.Aspects[1].Indications[8].State = model.SignalLightFlashing
	l.SignalProfiles = []model.SignalProfile{p}
	l.SignalDecoderProfiles = []model.SignalDecoderProfile{{ID: "nine", Name: "Nine lights", AspectCodes: map[string]int{"dark": 3, "all": 27}, Capabilities: &model.SignalDecoderCapabilities{MaxLights: 9, MaxTargets: 2, Flashing: true}}}
	d := &l.Signals[0]
	d.ProfileID, d.FallbackAspect = p.ID, p.FallbackAspect
	d.Downstream.Aspect = p.FallbackAspect
	d.Endpoint.DecoderProfileID, d.Endpoint.AspectCodes = "nine", nil
	d.Endpoint.AspectBindings = map[model.SignalAspectID]string{"DARK": "dark", "ALL": "all"}
	data, err := BuildLayoutArchive(time.Now(), l)
	if err != nil {
		t.Fatal(err)
	}
	svc := New(openArchiveStore(t), events.New(), clock.Real{})
	if err := svc.ImportLayout(context.Background(), model.User{Role: model.RoleAdministrator}, data, true); err != nil {
		t.Fatal(err)
	}
	out, err := svc.ExportLayout(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var doc LayoutDocument
	if err := readArchive(out, "layout", "layout.json", &doc); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(doc.Layout.SignalProfiles[0], p) || !reflect.DeepEqual(doc.Layout.SignalDecoderProfiles, l.SignalDecoderProfiles) {
		t.Fatal("complex profile metadata lost", doc.Layout.SignalProfiles)
	}
	for _, kind := range []string{"positions", "capabilities"} {
		t.Run(kind, func(t *testing.T) {
			oldLayout := l
			if kind == "positions" {
				oldLayout.SignalDecoderProfiles = nil
				oldLayout.Signals = nil
			} else {
				oldLayout.SignalProfiles = nil
				oldLayout.Signals = nil
			}
			old, err := writeArchive(Manifest{Format: FormatID, Version: 12, PackageType: "layout", CreatedAt: time.Now()}, "layout.json", LayoutDocument{Layout: oldLayout})
			if err != nil {
				t.Fatal(err)
			}
			if readArchive(old, "layout", "layout.json", &LayoutDocument{}) == nil {
				t.Fatal("new metadata accepted in legacy archive")
			}
		})
	}
}
