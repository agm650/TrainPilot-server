package store

import (
	"context"
	"errors"
	"testing"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/persistence/faults"
	driver "modernc.org/sqlite"
)

func TestLayoutConstraintExposesNeutralClassAndOriginalCause(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	err = s.ImportLayout(context.Background(), model.LayoutDefinition{
		FeedbackMappings: []model.FeedbackMapping{{Provider: "external", Address: 1, BlockID: "missing"}},
	}, false)
	if !errors.Is(err, faults.ErrConstraint) {
		t.Fatalf("missing neutral constraint: %v", err)
	}
	var cause *driver.Error
	if !errors.As(err, &cause) || err.Error() != cause.Error() {
		t.Fatal("driver diagnostic changed", err)
	}
	layout, err := s.ExportLayout(context.Background())
	if err != nil || len(layout.FeedbackMappings) != 0 {
		t.Fatal("failed import was not rolled back", err)
	}
}
