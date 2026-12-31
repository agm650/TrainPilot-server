package service

import (
	"context"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/persistence"
	"github.com/agm650/TrainPilot-server/internal/station"
)

type AuditRepository interface {
	QueueAudit(ctx context.Context, e persistence.AuditEvent)
}

// SessionUnitOfWork exposes atomic intentions. Implementations complete each
// operation in one persistence unit, without exposing SQL or a driver handle.
type SessionUnitOfWork interface {
	CreateVerifiedSession(ctx context.Context, sess model.Session, verifiedHash string) (err error)
	RotateSessionTokens(ctx context.Context, expected model.Session, accessHash, refreshHash string, accessExp, refreshExp time.Time, now func() time.Time) (err error)
}

// LeaseUnitOfWork exposes atomic intentions. Implementations complete each
// operation in one persistence unit, without exposing SQL or a driver handle.
type LeaseUnitOfWork interface {
	BeginLeaseStop(ctx context.Context, l model.ControlLease, reason string) (err error)
	CreateLease(ctx context.Context, l model.ControlLease) (err error)
	HeartbeatLease(ctx context.Context, id, sessionID string, renewed, expires time.Time) (err error)
	RecordLeaseStop(ctx context.Context, id string, after time.Time) (err error)
	ReleaseLeaseAt(ctx context.Context, id, sessionID, reason string, at time.Time) (err error)
	RenewActiveLeaseForCommand(ctx context.Context, id, locomotiveID, sessionID string, now, expires time.Time) (err error)
	TransferActiveLease(ctx context.Context, leaseID, userID, fromSessionID, toSessionID string, renewedAt, expiresAt time.Time) (model.ControlLease, error)
}

// RouteUnitOfWork exposes atomic intentions. Implementations complete each
// operation in one persistence unit, without exposing SQL or a driver handle.
type RouteUnitOfWork interface {
	ActivateRouteWithAdmission(ctx context.Context, id, sessionID string, admit func(write func() error) error) (err error)
	ReserveRouteWithAdmission(ctx context.Context, id, sessionID string, admit func(write func() error) error) (err error)
}

// RoutingUnitOfWork exposes atomic intentions. Implementations complete each
// operation in one persistence unit, without exposing SQL or a driver handle.
type RoutingUnitOfWork interface {
	SignalRoutingSnapshot(ctx context.Context) (persistence.SignalRoutingSnapshot, error)
}

// TurnoutUnitOfWork exposes atomic intentions. Implementations complete each
// operation in one persistence unit, without exposing SQL or a driver handle.
type TurnoutUnitOfWork interface {
	BeginTurnoutInitialization(ctx context.Context, expected model.Turnout, target string) (err error)
	PrepareDCCEXTurnoutCommand(ctx context.Context, expected model.Turnout, position string) (err error)
}

type AuthenticationRepository interface {
	AuditRepository
	SessionUnitOfWork
	GetUserByID(ctx context.Context, id string) (persistence.UserAuth, error)
	RevokeSession(ctx context.Context, id string, now time.Time) error
	SessionByAccessHash(ctx context.Context, hash string) (model.Session, error)
	SessionByRefreshHash(ctx context.Context, hash string) (model.Session, error)
	TouchSession(ctx context.Context, id string, now time.Time) (err error)
	UpdateLastLogin(ctx context.Context, userID string, now time.Time) error
}

type ControlRepository interface {
	AuditRepository
	LeaseUnitOfWork
	CompleteFunctionOff(ctx context.Context, leaseID string, number int) error
	GetLease(ctx context.Context, id string) (lease model.ControlLease, err error)
	GetLocomotive(ctx context.Context, id string) (x model.Locomotive, err error)
	GetUserByID(ctx context.Context, id string) (persistence.UserAuth, error)
	LiveLeases(ctx context.Context, _ time.Time) (leases []model.ControlLease, err error)
	LiveLeasesForSession(ctx context.Context, sessionID string) ([]model.ControlLease, error)
	PendingFunctionOffs(ctx context.Context) ([]persistence.FunctionOff, error)
	RequireFunctionOff(ctx context.Context, leaseID string, address, number int) error
	SessionByID(ctx context.Context, id string) (session model.Session, err error)
}

type OccupancyRepository interface {
	ListBlocks(ctx context.Context) ([]model.Block, error)
	ListOccupancySensorMappings(ctx context.Context) ([]model.OccupancySensorMapping, error)
	OccupancyProvider(ctx context.Context, id string) (model.OccupancyProvider, error)
}

type LocomotiveRepository interface {
	CreateLocomotive(ctx context.Context, x model.Locomotive) error
	DeleteLocomotive(ctx context.Context, id string) error
	GetLocomotive(ctx context.Context, id string) (x model.Locomotive, err error)
	ListLocomotives(ctx context.Context) (out []model.Locomotive, err error)
	LiveLeaseForLoco(ctx context.Context, locoID string) (model.ControlLease, error)
	UpdateLocomotive(ctx context.Context, x model.Locomotive) error
}

type TurnoutRepository interface {
	ConfirmDCCEXTurnoutDeclaration(ctx context.Context, b model.DCCEXTurnoutBinding) error
	GetTurnout(ctx context.Context, id string) (x model.Turnout, err error)
	GetTurnoutRuntimeState(ctx context.Context, id string) (state persistence.TurnoutRuntimeState, err error)
	ListDCCEXTurnoutBindings(ctx context.Context, identity string) ([]model.DCCEXTurnoutBinding, error)
	ListTurnouts(ctx context.Context) (out []model.Turnout, err error)
	ListTurnoutsByAccessoryAddress(ctx context.Context, address int) ([]model.Turnout, error)
	SetTurnoutCommandResult(ctx context.Context, id string, pending bool, status model.TurnoutCommandStatus) error
	SetTurnoutDesiredPosition(ctx context.Context, id, position string, pending bool) (err error)
	SetTurnoutObservation(ctx context.Context, id, position string, reportedStatus station.AccessoryReportState, quality station.AccessoryReportQuality) (err error)
	SyncDCCEXTurnoutBindings(ctx context.Context, identity string, occupiedIDs []int) ([]model.DCCEXTurnoutBinding, error)
	ValidateCurrentDCCEXTurnoutBinding(ctx context.Context, b model.DCCEXTurnoutBinding) error
}

type RailwayRepository interface {
	AuditRepository
	TurnoutUnitOfWork
	LocomotiveRepository
	TurnoutRepository
	OccupancyRepository
	ListBlockDefinitions(ctx context.Context) ([]model.BlockDefinition, error)
	ResolveOccupancySensorMapping(ctx context.Context, providerID, sensorID string) (model.ResolvedOccupancySensorMapping, error)
	ResourcesForBlock(ctx context.Context, blockID string) (model.BlockDefinition, error)
	SignalConfiguration(ctx context.Context) (profiles []model.SignalProfile, signals []model.SignalDefinition, err error)
}

type RouteRepository interface {
	AuditRepository
	RouteUnitOfWork
	ListRoutes(ctx context.Context) (out []model.Route, err error)
	ReleaseRoute(ctx context.Context, id, sessionID string) (err error)
	RouteBlockIDs(ctx context.Context, id string) ([]string, error)
	RouteHasActiveConflict(ctx context.Context, id string) (bool, error)
	RouteTurnoutRequirements(ctx context.Context, id string) (map[string]string, error)
	ValidateRouteActivation(ctx context.Context, id, sessionID string) error
}

type SignalRepository interface {
	AuditRepository
	RoutingUnitOfWork
	ExportLayout(ctx context.Context) (model.LayoutDefinition, error)
	ListSignalDecoderProfiles(ctx context.Context) ([]model.SignalDecoderProfile, error)
	SetSignal(ctx context.Context, value model.SignalDefinition) error
	Signal(ctx context.Context, id string) (model.SignalDefinition, error)
	SignalConfiguration(ctx context.Context) (profiles []model.SignalProfile, signals []model.SignalDefinition, err error)
}

type UserRepository interface {
	AuditRepository
	CreateFirstUser(ctx context.Context, user model.User, passwordHash string) error
	CreateUser(ctx context.Context, user model.User, passwordHash string) error
	GetUserByUsername(ctx context.Context, username string) (persistence.UserAuth, error)
	ListUsers(ctx context.Context) ([]model.User, error)
	SetPassword(ctx context.Context, username, passwordHash string, mustChange bool, now time.Time) error
	SetUserEnabled(ctx context.Context, username string, enabled bool, now time.Time) error
	SetUserRole(ctx context.Context, username string, role model.Role, now time.Time) error
	UserCount(ctx context.Context) (int, error)
}
