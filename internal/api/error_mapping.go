package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/agm650/TrainPilot-server/internal/maintenance"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/persistence/faults"
	"github.com/agm650/TrainPilot-server/internal/service"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/transfer"
)

func maintenanceProblem(err error) problem {
	for _, rule := range []struct {
		target error
		status int
		code   string
	}{
		{maintenance.ErrInvalidRequest, http.StatusBadRequest, "maintenance_invalid_request"},
		{maintenance.ErrBusy, http.StatusConflict, "maintenance_busy"},
		{faults.ErrUnavailable, http.StatusServiceUnavailable, "maintenance_unavailable"},
		{context.DeadlineExceeded, http.StatusServiceUnavailable, "maintenance_unavailable"},
		{context.Canceled, http.StatusServiceUnavailable, "maintenance_unavailable"},
	} {
		if errors.Is(err, rule.target) {
			category := categoryForStatus(rule.status)
			if rule.status >= 500 {
				category = "internal"
			}
			return problem{Type: "about:blank", Title: http.StatusText(rule.status), Status: rule.status, Detail: "maintenance could not complete", Code: rule.code, Category: category}
		}
	}
	return classifiedProblem(err, "maintenance_failed", false)
}

// Status precedence and operation-code precedence intentionally differ. In a
// joined error a not-found status can coexist with an offline code. Priorities
// preserve that historical contract independently of errors.Join argument order.
// A zero status delegates to another matching rule (notably ErrConflict).
type errorRule struct {
	target         error
	status         int
	code, category string
	priority       int
}

var commonErrorRules = []errorRule{
	{target: service.ErrStorageUnavailable, status: http.StatusServiceUnavailable},
	{target: station.ErrAccessoryInitializationRequired, status: http.StatusConflict},
	{target: service.ErrSignalUnavailable, status: http.StatusServiceUnavailable, code: "signal_unavailable", priority: 23, category: "station_unavailable"},
	{target: service.ErrSignalUnsafe, status: http.StatusConflict, code: "signal_unsafe", priority: 24, category: "safety"},
	{target: service.ErrSignalBusy, status: http.StatusConflict, code: "signal_busy", priority: 25},
	{target: service.ErrSignalMode, status: http.StatusConflict, code: "signal_manual_mode_required", priority: 26},
	{target: service.ErrSignalAutomaticUnavailable, status: http.StatusConflict, code: "signal_automatic_unavailable", priority: 27},
	{target: station.ErrInvalidExtendedAccessoryAddress, status: http.StatusBadRequest},
	{target: station.ErrInvalidExtendedAccessoryAspect, status: http.StatusBadRequest},
	{target: faults.ErrNotFound, status: http.StatusNotFound},
	{target: service.ErrRouteOccupied, status: http.StatusConflict, code: "route_occupied", priority: 12},
	{target: service.ErrRouteOccupancyUnknown, status: http.StatusConflict, code: "route_occupancy_unknown", priority: 13},
	{target: service.ErrRouteConflict, status: http.StatusConflict, code: "route_conflict", priority: 14},
	{target: faults.ErrConflict, status: http.StatusConflict},
	{target: service.ErrPermissionDenied, status: http.StatusForbidden, code: "permission_denied", priority: 11},
	{target: model.ErrInvalidSignalLayout, status: http.StatusBadRequest, code: "signal_layout_invalid", priority: 28},
	{target: model.ErrInvalidSignal, status: http.StatusBadRequest},
	{target: model.ErrInvalidSignalProfile, status: http.StatusBadRequest},
	{target: model.ErrInvalidLayoutPresentation, status: http.StatusBadRequest},
	{target: faults.ErrSignalAnchorUpgradeRequired, status: http.StatusConflict, code: "layout_signal_anchor_upgrade_required", priority: 29},
	{target: service.ErrValidation, status: http.StatusBadRequest, code: "validation_failed", priority: 15},
	{target: service.ErrInvalidTurnoutPosition, status: http.StatusBadRequest, code: "invalid_turnout_position", priority: 17},
	{target: transfer.ErrInvalidArchive, status: http.StatusBadRequest, code: "invalid_archive", priority: 30},
	{target: station.ErrOffline, status: http.StatusServiceUnavailable, code: "station_offline", priority: 1, category: "station_unavailable"},
	{target: station.ErrUnsupported, status: http.StatusConflict, code: "station_unsupported", priority: 2},
	{target: service.ErrLeaseNotOwned, status: http.StatusConflict, code: "lease_not_owned", priority: 7},
	{target: service.ErrLeaseNotActive, status: http.StatusConflict, code: "lease_not_active", priority: 8},
	{target: service.ErrLeaseOwnedByOtherUser, status: http.StatusConflict, code: "lease_owned_by_other_user", priority: 9},
	{target: service.ErrLeaseTakeoverConflict, status: http.StatusConflict, code: "lease_takeover_conflict", priority: 10},
	{target: service.ErrEmergencyStopActive, status: http.StatusConflict, code: "emergency_stop_active", priority: 3, category: "safety"},
	{target: service.ErrTrackPowerOff, status: http.StatusConflict, code: "track_power_off", priority: 4, category: "safety"},
	{target: service.ErrTrackPowerUnknown, status: http.StatusConflict, code: "track_power_unknown", priority: 5, category: "safety"},
	{target: service.ErrSafetyPreempted, status: http.StatusConflict, code: "safety_command_preempted", priority: 6, category: "safety"},
	{target: service.ErrTurnoutBusy, status: http.StatusConflict, code: "turnout_busy", priority: 18},
	{target: service.ErrTurnoutTransitionFailed, status: http.StatusConflict, code: "turnout_transition_failed", priority: 21},
	{target: service.ErrTurnoutConfirmationTimeout, status: http.StatusConflict, code: "turnout_confirmation_timeout", priority: 16},
	{target: service.ErrUnsafeTurnoutTransition, status: http.StatusConflict, code: "unsafe_turnout_transition", priority: 22},
	{target: faults.ErrTurnoutConfigurationPending, status: 0, code: "turnout_configuration_pending", priority: 19},
	{target: faults.ErrAccessoryAddressConflict, status: 0, code: "accessory_address_conflict", priority: 20},
}

type errorClassification struct {
	status         int
	code, category string
}

func classifyError(err error, fallback string) errorClassification {
	result := errorClassification{status: http.StatusInternalServerError, code: fallback}
	foundStatus := false
	priority := len(commonErrorRules) + 1
	for _, rule := range commonErrorRules {
		if !errors.Is(err, rule.target) {
			continue
		}
		if !foundStatus && rule.status != 0 {
			result.status = rule.status
			foundStatus = true
		}
		if rule.code != "" && rule.priority < priority {
			result.code, result.category, priority = rule.code, rule.category, rule.priority
		}
	}
	if result.category == "" {
		result.category = categoryForStatus(result.status)
	}
	return result
}
func statusFor(err error) int { return classifyError(err, "").status }

// Operation overrides preserve turnout-specific order, fixed details and the
// status category. They deliberately do not inherit the common operation code.
var turnoutErrorOverrides = []struct {
	target       error
	code, detail string
}{
	{station.ErrAccessoryInitializationRequired, "turnout_initialization_required", "turnout requires explicit initialization before normal control"},
	{faults.ErrNotFound, "turnout_not_found", "turnout not found"},
	{service.ErrInvalidTurnoutPosition, "invalid_turnout_position", ""},
	{service.ErrTurnoutBusy, "turnout_busy", "turnout is busy"},
	{service.ErrTurnoutConfirmationTimeout, "turnout_confirmation_timeout", "turnout confirmation timed out"},
	{station.ErrOffline, "station_offline", "command station is offline"},
	{station.ErrUnsupported, "station_unsupported", "command station does not support accessories"},
	{service.ErrTurnoutTransitionFailed, "turnout_transition_failed", "turnout transition failed"},
	{service.ErrPermissionDenied, "permission_denied", ""},
}

func classifiedProblem(err error, fallback string, turnout bool) problem {
	c := classifyError(err, fallback)
	detail := err.Error()
	if turnout {
		c.code = fallback
		c.category = categoryForStatus(c.status)
		for _, override := range turnoutErrorOverrides {
			if !errors.Is(err, override.target) {
				continue
			}
			c.code = override.code
			if override.detail != "" {
				detail = override.detail
			}
			break
		}
	}
	if c.status >= 500 && c.status != http.StatusServiceUnavailable {
		c.code, detail = "internal_error", "internal server error"
		if !turnout {
			c.category = "internal"
		}
	}
	return problem{Type: "about:blank", Title: http.StatusText(c.status), Status: c.status, Detail: detail, Code: c.code, Category: c.category}
}

// This operation has a distinct historical status and redaction policy.
func writeOccupancyProblem(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, faults.ErrNotFound):
		writeProblem(w, http.StatusNotFound, "occupancy_sensor_not_found", "external occupancy provider or sensor not found")
	case errors.Is(err, service.ErrOccupancySequenceStale):
		writeProblem(w, http.StatusConflict, "occupancy_sequence_stale", "occupancy sequence is older than the accepted sequence")
	case errors.Is(err, service.ErrOccupancySequenceConflict):
		writeProblem(w, http.StatusConflict, "occupancy_sequence_conflict", "occupancy sequence conflicts with the accepted observation")
	case errors.Is(err, model.ErrInvalidOccupancy):
		writeProblem(w, http.StatusBadRequest, "invalid_occupancy_observation", err.Error())
	default:
		writeProblem(w, http.StatusInternalServerError, "internal_error", "internal server error")
	}
}

// This operation has a distinct historical status and redaction policy.
func writeSimulatorScenarioProblem(w http.ResponseWriter, err error) {
	status := http.StatusConflict
	code := "simulator_scenario_conflict"
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		code = "simulator_scenario_stopped"
	}
	writeProblem(w, status, code, err.Error())
}

// Authentication has fixed, redacted details. Login and refresh deliberately
// keep their historical 401 policy; bearer authentication distinguishes storage
// failure before expiry. Plain UserService.Verify errors require no string match.
type authenticationOperation uint8

const (
	authenticationLogin authenticationOperation = iota
	authenticationRefresh
	authenticationBearer
)

func writeAuthenticationProblem(w http.ResponseWriter, err error, operation authenticationOperation) {
	var limited *service.LoginRateLimitError
	if operation == authenticationLogin && errors.As(err, &limited) {
		seconds := int((limited.RetryAfter + time.Second - 1) / time.Second)
		if seconds < 1 {
			seconds = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		writeProblem(w, http.StatusTooManyRequests, "login_rate_limited", "authentication is temporarily limited")
		return
	}
	status, code, detail := http.StatusUnauthorized, "invalid_credentials", "authentication failed"
	switch operation {
	case authenticationRefresh:
		code, detail = "invalid_refresh_token", "refresh token is invalid"
		if errors.Is(err, service.ErrRefreshTokenExpired) {
			code, detail = "expired_refresh_token", "refresh token expired"
		}
	case authenticationBearer:
		code = "invalid_token"
		if errors.Is(err, service.ErrStorageUnavailable) {
			status, code, detail = http.StatusServiceUnavailable, "storage_unavailable", "authentication is temporarily unavailable"
		} else if errors.Is(err, service.ErrAccessTokenExpired) {
			code, detail = "expired_token", "access token expired"
		}
	}
	writeProblem(w, status, code, detail)
}
