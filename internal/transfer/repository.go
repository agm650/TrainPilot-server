package transfer

import (
	"context"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/persistence"
)

// LayoutUnitOfWork validates and applies complete atomic layout intentions.
type LayoutUnitOfWork interface {
	ImportLayoutVersion(ctx context.Context, layout model.LayoutDefinition, replace bool, version int) error
	PlanLayoutImport(ctx context.Context, layout model.LayoutDefinition, replace bool, version int) (plan persistence.LayoutImportPlan, err error)
}

type RollingStockRepository interface {
	ListLocomotives(ctx context.Context) (out []model.Locomotive, err error)
	ReplaceLocomotives(ctx context.Context, items []model.Locomotive, replace bool) error
}

type Repository interface {
	LayoutUnitOfWork
	RollingStockRepository
	ExportLayout(ctx context.Context) (model.LayoutDefinition, error)
	QueueAudit(ctx context.Context, e persistence.AuditEvent)
}
