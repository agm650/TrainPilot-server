package persistence

import (
	"time"

	"github.com/agm650/TrainPilot-server/internal/domain"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station"
)

type UserAuth struct {
	User         model.User
	PasswordHash string
}

type AuditEvent struct {
	ID                                                       string
	OccurredAt                                               time.Time
	ActorType, ActorID, Action, TargetType, TargetID, Source string
	Details                                                  any
}

type TurnoutRuntimeState struct {
	ID               string
	DesiredPosition  string
	ReportedPosition string
	Pending          bool
	ReportedStatus   station.AccessoryReportState
	Quality          station.AccessoryReportQuality
	CommandStatus    model.TurnoutCommandStatus
}

type SignalRoutingSnapshot struct {
	Definitions map[string]model.RouteDefinition
	Routes      map[string]model.Route
	Turnouts    map[string]model.Turnout
}

type FunctionOff struct {
	LeaseID, SessionID, LocomotiveID string
	Address, Number                  int
}

type LayoutImportEffects = domain.LayoutImportEffects
type LayoutImportPlan = domain.LayoutImportPlan

const SessionTouchInterval = 30 * time.Second
