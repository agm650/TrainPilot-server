package store

import (
	"context"
	"github.com/agm650/TrainPilot-server/internal/domain"
	"github.com/agm650/TrainPilot-server/internal/model"
)

type LayoutImportEffects = domain.LayoutImportEffects
type LayoutImportPlan = domain.LayoutImportPlan

func (s *Store) PlanLayoutImport(ctx context.Context, layout model.LayoutDefinition, replace bool, version int) (plan LayoutImportPlan, err error) {
	err = s.importLayoutVersion(ctx, layout, replace, true, version, &plan)
	if err == errLayoutDryRun {
		err = nil
	}
	return
}

func (s *Store) ImportLayoutVersion(ctx context.Context, layout model.LayoutDefinition, replace bool, version int) error {
	return s.importLayoutVersion(ctx, layout, replace, false, version, nil)
}
