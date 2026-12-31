// Package domain contains pure application decisions over model values.
package domain

import "github.com/agm650/TrainPilot-server/internal/persistence/faults"

var (
	ErrConflict                    = faults.ErrConflict
	ErrRouteConflict               = faults.ErrRouteConflict
	ErrTurnoutConfigurationPending = faults.ErrTurnoutConfigurationPending
	ErrAccessoryAddressConflict    = faults.ErrAccessoryAddressConflict
	ErrSignalAnchorUpgradeRequired = faults.ErrSignalAnchorUpgradeRequired
)
