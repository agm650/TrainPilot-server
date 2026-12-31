package transfer

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/persistence"
	"github.com/agm650/TrainPilot-server/internal/persistence/faults"
)

type validationRepository struct {
	Repository
	failure error
}

func (r validationRepository) PlanLayoutImport(context.Context, model.LayoutDefinition, bool, int) (persistence.LayoutImportPlan, error) {
	return persistence.LayoutImportPlan{}, r.failure
}

func TestValidationRepositoryPropagatesUncertainOutcomeWithoutDriverDependency(t *testing.T) {
	archive, err := BuildLayoutArchive(time.Now().UTC(), model.LayoutDefinition{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		failure error
		invalid bool
	}{
		{"constraint", faults.Classify(errors.New("original constraint detail"), faults.ErrConstraint), true},
		{"uncertain constraint", errors.Join(faults.ErrConstraint, faults.ErrTransactionUncertain), false},
		{"cancellation", errors.Join(faults.ErrConstraint, context.Canceled), false},
		{"unexpected", errors.New("unexpected persistence failure"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := New(validationRepository{failure: tc.failure}, events.New(), clock.Real{})
			result, err := s.ValidateLayout(context.Background(), model.User{Role: model.RoleAdministrator}, archive, false)
			if tc.invalid {
				if err != nil || result.Valid || len(result.Errors) != 1 || result.Errors[0].Message != tc.failure.Error() {
					t.Fatal(result, err)
				}
			} else if !errors.Is(err, tc.failure) {
				t.Fatalf("uncertain/unexpected error treated as validation: %v", err)
			}
		})
	}
}
