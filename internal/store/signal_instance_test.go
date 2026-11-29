package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/agm650/TrainPilot-server/internal/model"
)

func TestSignalInstanceProfileSurvivesRestartAndTemplateRemoval(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "instances.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.ImportLayout(ctx, signalTestLayout(), true); err != nil {
		t.Fatal(err)
	}
	p := model.SNCFBAL3Profile()
	if err := db.SetSignalProfile(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateSignal(ctx, testSignalDefinition()); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteSignalProfile(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	d, err := db.Signal(ctx, "s1")
	if err != nil {
		t.Fatal(err)
	}
	owned, err := db.SignalProfile(ctx, d.ProfileID)
	if err != nil || owned.OwnerSignalID != "s1" || owned.SourceProfileID != p.ID || len(owned.Aspects) != 3 {
		t.Fatal(owned, err)
	}
	if err := db.DeleteSignal(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	profiles, err := db.ListSignalProfiles(ctx)
	if err != nil || len(profiles) != 0 {
		t.Fatal("orphaned instance profile", profiles, err)
	}
}
