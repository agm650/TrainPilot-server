package api

import (
	"context"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/persistence"
)

type ReadinessRepository interface {
	CheckReady(ctx context.Context) (err error)
	ReadinessProbeFailed() bool
}

type SessionRepository interface {
	SessionByID(ctx context.Context, id string) (session model.Session, err error)
	TouchSession(ctx context.Context, id string, now time.Time) (err error)
}

type AuditRepository interface {
	QueueAudit(ctx context.Context, e persistence.AuditEvent)
}

type OccupancyRepository interface {
	OccupancyProvider(ctx context.Context, id string) (model.OccupancyProvider, error)
	ResourcesForBlock(ctx context.Context, blockID string) (model.BlockDefinition, error)
}

type LayoutRepository interface {
	GetLayoutPresentation(ctx context.Context) (model.LayoutPresentation, error)
	GetTopologyDefinition(ctx context.Context) (model.LayoutDefinition, error)
	GetTurnout(ctx context.Context, id string) (x model.Turnout, err error)
	LayoutPresentationDefinition(ctx context.Context) (out model.LayoutPresentationDefinition, err error)
	ListBlockDefinitions(ctx context.Context) ([]model.BlockDefinition, error)
	UpdateLayoutPresentation(ctx context.Context, p model.LayoutPresentation, etag string) (out model.LayoutPresentationDefinition, changed bool, err error)
}

type SignalConfigurationRepository interface {
	CreateSignal(ctx context.Context, value model.SignalDefinition) error
	CreateSignalDecoderProfile(ctx context.Context, p model.SignalDecoderProfile) error
	CreateSignalProfile(ctx context.Context, p model.SignalProfile) error
	DeleteSignal(ctx context.Context, id string) error
	DeleteSignalDecoderProfile(ctx context.Context, id string) error
	DeleteSignalProfile(ctx context.Context, id string) error
	ListSignalDecoderProfiles(ctx context.Context) ([]model.SignalDecoderProfile, error)
	ListSignalProfiles(ctx context.Context) ([]model.SignalProfile, error)
	ListSignals(ctx context.Context) ([]model.SignalDefinition, error)
	Signal(ctx context.Context, id string) (model.SignalDefinition, error)
	SignalConfiguration(ctx context.Context) (profiles []model.SignalProfile, signals []model.SignalDefinition, err error)
	SignalConfigurationWithDecoders(ctx context.Context) (profiles []model.SignalProfile, signals []model.SignalDefinition, decoders []model.SignalDecoderProfile, err error)
	SignalDecoderProfile(ctx context.Context, id string) (model.SignalDecoderProfile, error)
	SignalProfile(ctx context.Context, id string) (model.SignalProfile, error)
	UpdateSignal(ctx context.Context, value model.SignalDefinition) error
	UpdateSignalDecoderProfile(ctx context.Context, p model.SignalDecoderProfile) error
	UpdateSignalProfile(ctx context.Context, p model.SignalProfile) error
}

type Repository interface {
	ReadinessRepository
	SessionRepository
	AuditRepository
	OccupancyRepository
	LayoutRepository
	SignalConfigurationRepository
}
