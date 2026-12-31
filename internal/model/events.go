package model

import (
	"time"

	"github.com/agm650/TrainPilot-server/internal/station"
)

// A pointer preserves an explicitly supplied empty userId, while observations
// and system-generated commands omit it. Booleans must always be serialized.
type TrackPowerChanged struct {
	Enabled bool    `json:"enabled"`
	UserID  *string `json:"userId,omitempty"`
}
type TrackEmergencyStop struct {
	Active bool    `json:"active"`
	UserID *string `json:"userId,omitempty"`
}
type StationStatusChanged struct {
	Connectivity station.Connectivity `json:"connectivity"`
	LastSeen     *time.Time           `json:"lastSeen"`
}
type RouteReserved struct {
	RouteID   string `json:"routeId"`
	SessionID string `json:"sessionId"`
}
type RouteChanged struct {
	RouteID string `json:"routeId"`
}
type TurnoutCommanded struct {
	TurnoutID      string `json:"turnoutId"`
	TargetPosition string `json:"targetPosition"`
}
type TurnoutCommandFailedEvent struct {
	TurnoutID      string `json:"turnoutId"`
	TargetPosition string `json:"targetPosition"`
	Reason         string `json:"reason"`
}
type TurnoutStateChanged struct {
	TurnoutID        string                         `json:"turnoutId"`
	DesiredPosition  string                         `json:"desiredPosition"`
	ReportedPosition string                         `json:"reportedPosition"`
	ReportedStatus   station.AccessoryReportState   `json:"reportedStatus"`
	Pending          bool                           `json:"pending"`
	CommandStatus    TurnoutCommandStatus           `json:"commandStatus"`
	ReportQuality    station.AccessoryReportQuality `json:"reportQuality,omitempty"`
}
type LocomotiveDeleted struct {
	LocomotiveID string `json:"locomotiveId"`
}
type LocomotiveSpeedChanged struct {
	LocomotiveID string            `json:"locomotiveId"`
	Speed        int               `json:"speed"`
	Direction    station.Direction `json:"direction"`
	UserID       string            `json:"userId"`
}
type LocomotiveFunctionChanged struct {
	LocomotiveID string `json:"locomotiveId"`
	Function     int    `json:"function"`
	Enabled      bool   `json:"enabled"`
}
type LocomotiveControlExpired struct {
	LeaseID      string    `json:"leaseId"`
	LocomotiveID string    `json:"locomotiveId"`
	Reason       string    `json:"reason"`
	ReleaseAfter time.Time `json:"releaseAfter"`
}
type LayoutPresentationChanged struct {
	Revision string `json:"revision"`
}
type RollingStockImported struct {
	Count   int    `json:"count"`
	Replace bool   `json:"replace"`
	UserID  string `json:"userId"`
}
type LayoutImported struct {
	Blocks   int    `json:"blocks"`
	Turnouts int    `json:"turnouts"`
	Routes   int    `json:"routes"`
	Replace  bool   `json:"replace"`
	UserID   string `json:"userId"`
}
