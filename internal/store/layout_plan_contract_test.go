package store

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/agm650/TrainPilot-server/internal/model/topologyfixture"
)

func TestLayoutValidationPlanAndApplyShareDecisions(t *testing.T) {
	for _, merge := range []bool{false, true} {
		for _, condition := range []string{"valid", "pending", "address_conflict"} {
			name := condition + "/replace"
			if merge {
				name = condition + "/merge"
			}
			t.Run(name, func(t *testing.T) {
				ctx := context.Background()
				s, err := Open(":memory:")
				if err != nil {
					t.Fatal(err)
				}
				defer s.Close()
				initial := topologyfixture.Simple()
				if err := s.ImportLayout(ctx, initial, true); err != nil {
					t.Fatal(err)
				}
				incoming := topologyfixture.Simple()
				incoming.Turnouts[0].Name = "Updated"
				var want error
				switch condition {
				case "pending":
					if _, err := s.DB.ExecContext(ctx, `UPDATE turnouts SET pending=1,command_status='pending'`); err != nil {
						t.Fatal(err)
					}
					want = ErrTurnoutConfigurationPending
				case "address_conflict":
					duplicate := incoming.Turnouts[0]
					duplicate.ID = "other"
					incoming.Turnouts = append(incoming.Turnouts, duplicate)
					want = ErrAccessoryAddressConflict
				}
				before, err := s.ExportLayout(ctx)
				if err != nil {
					t.Fatal(err)
				}
				validationErr := s.ValidateLayoutImport(ctx, incoming, !merge)
				_, planErr := s.PlanLayoutImport(ctx, incoming, !merge, 0)
				after, err := s.ExportLayout(ctx)
				if err != nil || !reflect.DeepEqual(before, after) {
					t.Fatal("dry runs changed definitions", err)
				}
				applyErr := s.ImportLayout(ctx, incoming, !merge)
				for _, got := range []error{validationErr, planErr, applyErr} {
					if want == nil {
						if got != nil {
							t.Fatal(got)
						}
					} else if !errors.Is(got, want) {
						t.Fatalf("got %v; want %v", got, want)
					}
				}
				if want != nil {
					if validationErr.Error() != planErr.Error() || validationErr.Error() != applyErr.Error() {
						t.Fatal("error details differ")
					}
					final, err := s.ExportLayout(ctx)
					if err != nil || !reflect.DeepEqual(before, final) {
						t.Fatal("rejected import changed definitions", err)
					}
				} else {
					turnout, err := s.GetTurnout(ctx, initial.Turnouts[0].ID)
					if err != nil || turnout.Name != "Updated" {
						t.Fatal(turnout, err)
					}
				}
			})
		}
	}
}
