// Package domain contains pure application decisions over model values.
package domain

import (
	"errors"
	"fmt"
)

var (
	ErrConflict                    = errors.New("conflict")
	ErrRouteConflict               = errors.New("route conflicts with another reserved or active route")
	ErrTurnoutConfigurationPending = fmt.Errorf("%w: turnout configuration is pending", ErrConflict)
	ErrAccessoryAddressConflict    = fmt.Errorf("%w: accessory address is already assigned", ErrConflict)
	ErrSignalAnchorUpgradeRequired = errors.New("layout signal anchor upgrade required")
)
