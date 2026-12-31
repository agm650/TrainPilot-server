package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/model/routefixture"
)

func TestSQLiteRouteConflictMatchesDomainContract(t *testing.T) {
	for _, tc := range routefixture.Conflicts() {
		t.Run(tc.Name, func(t *testing.T) {
			s, err := Open(filepath.Join(t.TempDir(), "conflict.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			ctx := context.Background()
			exec := func(query string, args ...any) {
				t.Helper()
				if _, err := s.DB.ExecContext(ctx, query, args...); err != nil {
					t.Fatal(err)
				}
			}
			defs := map[string]model.RouteDefinition{tc.Candidate.ID: tc.Candidate, tc.Other.ID: tc.Other}
			for id, def := range defs {
				state := "idle"
				if id != tc.Candidate.ID && tc.OtherState != "missing" {
					state = tc.OtherState
				}
				exec("INSERT INTO routes(id,name,state) VALUES(?,?,?)", id, def.Name, state)
				for _, block := range def.BlockIDs {
					exec("INSERT OR IGNORE INTO blocks(id,name) VALUES(?,?)", block, block)
					exec("INSERT INTO route_blocks(route_id,block_id) VALUES(?,?)", id, block)
				}
				for turnout, position := range def.TurnoutStates {
					exec("INSERT OR IGNORE INTO turnouts(id,name,dcc_address) VALUES(?,?,1)", turnout, turnout)
					exec("INSERT INTO route_turnouts(route_id,turnout_id,required_state) VALUES(?,?,?)", id, turnout, position)
				}
			}
			for id, def := range defs {
				for _, other := range def.ConflictRouteIDs {
					exec("INSERT INTO route_conflicts(route_id,conflict_route_id) VALUES(?,?)", id, other)
				}
			}
			got, err := s.RouteHasActiveConflict(ctx, tc.Candidate.ID)
			if err != nil || got != tc.Want {
				t.Fatalf("SQL conflict=%v want=%v err=%v", got, tc.Want, err)
			}
			err = s.ReserveRoute(ctx, tc.Candidate.ID, "owner")
			if tc.Want {
				if !errors.Is(err, ErrConflict) {
					t.Fatalf("reservation conflict: %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			exec("UPDATE routes SET state='reserved',reserved_by_session='owner' WHERE id=?", tc.Candidate.ID)
			err = s.ActivateRoute(ctx, tc.Candidate.ID, "owner")
			if (err == nil) == tc.Want {
				t.Fatalf("activation=%v conflict=%v", err, tc.Want)
			}
		})
	}
}
