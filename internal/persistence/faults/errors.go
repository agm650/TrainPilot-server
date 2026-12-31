// Package faults defines persistence errors without importing a driver.
package faults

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

var ErrNotFound = errors.New("not found")
var ErrRouteOccupied = errors.New("route contains an occupied block")
var ErrRouteOccupancyUnknown = errors.New("route contains a block with unknown occupancy")
var ErrSessionExpired = errors.New("session expired before rotation")
var ErrPresentationRevisionConflict = errors.New("layout presentation revision conflict")
var ErrTransactionUncertain = errors.New("sqlite transaction rollback failed")
var ErrConstraint = errors.New("persistence constraint violated")
var ErrUnavailable = errors.New("persistence unavailable")

type classified struct{ cause, kind error }

func (e classified) Error() string        { return e.cause.Error() }
func (e classified) Unwrap() error        { return e.cause }
func (e classified) Is(target error) bool { return target == e.kind }

// Classify retains the original diagnostic and errors.As chain while exposing
// a driver-independent class to consumers.
func Classify(err, kind error) error {
	if err == nil {
		return nil
	}
	return classified{cause: err, kind: kind}
}
