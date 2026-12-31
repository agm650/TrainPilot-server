package service

import (
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station"
)

// Membership in turnoutObservations.endpoints records the presence of an observation.
// Every field is read and written under RailwayService.accessoryMu. Local
// confirmation is separate from the driver's generation/epoch fences.
type accessoryEndpointState struct {
	position     model.AccessoryPosition
	report       station.AccessoryReportState
	quality      station.AccessoryReportQuality
	confirmation uint64
}
