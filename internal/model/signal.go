package model

import (
	"errors"
	"fmt"
	"strings"

	"github.com/agm650/TrainPilot-server/internal/station"
)

// These are initial portable signalling limits, independent from basic
// accessory addressing. SIG-003 also validates each driver's actual limits.
const (
	MinSignalLinearAddress = station.MinExtendedAccessoryAddress
	MaxSignalLinearAddress = station.MaxExtendedAccessoryAddress
	MinSignalAspectCode    = station.MinExtendedAccessoryAspect
	MaxSignalAspectCode    = station.MaxExtendedAccessoryAspect
)

type SignalMode string

const (
	SignalModeManual    SignalMode = "manual"
	SignalModeAutomatic SignalMode = "automatic"
)

type SignalEndpointKind string

const SignalEndpointDCCExtended SignalEndpointKind = "dcc-extended"

// Manufacturer and country are intentionally absent from the wire mapping.
type SignalEndpoint struct {
	DecoderProfileID string                    `json:"decoderProfileId,omitempty"`
	AspectBindings   map[SignalAspectID]string `json:"aspectBindings,omitempty"`
	Kind             SignalEndpointKind        `json:"kind"`
	LinearAddress    int                       `json:"linearAddress"`
	AspectCodes      map[SignalAspectID]int    `json:"aspectCodes,omitempty"`
}

type SignalPlacement struct {
	TrackSectionID string `json:"trackSectionId"`
	EntryNodeID    string `json:"entryNodeId"`
}

type SignalDownstreamKind string

const (
	SignalDownstreamSignal   SignalDownstreamKind = "signal"
	SignalDownstreamTerminal SignalDownstreamKind = "terminal"
)

type SignalDownstream struct {
	Kind     SignalDownstreamKind `json:"kind"`
	SignalID string               `json:"signalId,omitempty"`
	Aspect   SignalAspectID       `json:"aspect,omitempty"`
}

// Each route has its own explicit downstream. A signal never chooses a route
// from decoder codes or from an arbitrary ordering of topology branches.
type SignalRouteBinding struct {
	RouteID    string           `json:"routeId"`
	Downstream SignalDownstream `json:"downstream"`
	Indication SignalAspectID   `json:"indication,omitempty"`
}

// SignalDefinition contains configuration only. Cross-resource references
// and oriented continuity are validated by the layout layer in SIG-006.
type SignalDefinition struct {
	// Write-only atomic configuration input. Stored configurations reference their owned profile.
	ProfileConfiguration *SignalProfile       `json:"profileConfiguration,omitempty"`
	ID                   string               `json:"id"`
	Name                 string               `json:"name"`
	ProfileID            string               `json:"profileId"`
	MainSignalID         string               `json:"mainSignalId,omitempty"`
	Mode                 SignalMode           `json:"mode,omitempty"`
	Placement            SignalPlacement      `json:"placement"`
	ProtectedBlockID     string               `json:"protectedBlockId"`
	Downstream           SignalDownstream     `json:"downstream"`
	Routes               []SignalRouteBinding `json:"routes,omitempty"`
	FallbackAspect       SignalAspectID       `json:"fallbackAspect,omitempty"`
	Endpoint             SignalEndpoint       `json:"endpoint"`
}

var ErrInvalidSignal = errors.New("invalid signal definition")

func NormalizeSignalDefinition(s SignalDefinition, profile SignalProfile) (SignalDefinition, error) {
	if err := ValidateSignalProfile(profile); err != nil {
		return SignalDefinition{}, fmt.Errorf("%w: %w", ErrInvalidSignal, err)
	}
	if s.Mode == "" {
		s.Mode = SignalModeManual
	}
	if s.FallbackAspect == "" {
		s.FallbackAspect = profile.FallbackAspect
	}
	if err := validateSignalDefinition(s, profile); err != nil {
		return SignalDefinition{}, err
	}
	return s, nil
}

func ValidateSignalDefinition(s SignalDefinition, profile SignalProfile) error {
	_, err := NormalizeSignalDefinition(s, profile)
	return err
}

func validateSignalDefinition(s SignalDefinition, profile SignalProfile) error {
	invalid := func(format string, args ...any) error {
		return fmt.Errorf("%w: %s", ErrInvalidSignal, fmt.Sprintf(format, args...))
	}
	if !validSignalID(s.ID) || strings.TrimSpace(s.Name) == "" || s.ProfileID != profile.ID {
		return invalid("id/name are required and profile must match")
	}
	if s.Mode != SignalModeManual && s.Mode != SignalModeAutomatic {
		return invalid("unsupported mode %q", s.Mode)
	}
	if s.Mode == SignalModeAutomatic && !profile.SupportsAutomatic() {
		return invalid("automatic mode requires an explicit supported ruleset")
	}
	if s.MainSignalID != "" && (profile.RuleSetID != SignalRuleSetDirection3 || !validSignalID(s.MainSignalID) || s.MainSignalID == s.ID) {
		return invalid("only a direction indicator may reference another main signal")
	}
	if profile.RuleSetID == SignalRuleSetDirection3 && len(s.Routes) == 0 {
		return invalid("direction indicator requires explicit route bindings")
	}
	if profile.RuleSetID == SignalRuleSetProtectedBAL4 && len(s.Routes) == 0 {
		return invalid("protected BAL requires explicit route bindings")
	}
	if !validSignalID(s.Placement.TrackSectionID) || !validSignalID(s.Placement.EntryNodeID) || !validSignalID(s.ProtectedBlockID) {
		return invalid("oriented placement and protected block are required")
	}
	fallback, found := profile.Aspect(s.FallbackAspect)
	if !found || fallback.Role != SignalRoleStop {
		return invalid("fallback must be a declared stop aspect")
	}
	if profile.RuleSetID == SignalRuleSetProtectedBAL4 && s.FallbackAspect != profile.FallbackAspect {
		return invalid("protected BAL cannot replace its protective fallback with the block stop")
	}
	if len(s.Routes) == 0 {
		if err := validateSignalDownstream(s.Downstream, profile); err != nil {
			return invalid("%s", err)
		}
	} else {
		if s.Downstream != (SignalDownstream{}) {
			return invalid("route bindings and a fixed downstream are mutually exclusive")
		}
		seen := map[string]bool{}
		for _, binding := range s.Routes {
			if !validSignalID(binding.RouteID) || seen[binding.RouteID] {
				return invalid("route ids must be non-empty and unique")
			}
			seen[binding.RouteID] = true
			if profile.RuleSetID == SignalRuleSetDirection3 {
				aspect, found := profile.Aspect(binding.Indication)
				if !found || aspect.Role != SignalRoleOther {
					return invalid("direction route must map to a declared direction indication")
				}
			} else if binding.Indication != "" {
				return invalid("only direction routes may map an indication")
			}
			if err := validateSignalDownstream(binding.Downstream, profile); err != nil {
				return invalid("route %q: %s", binding.RouteID, err)
			}
		}
	}

	e := s.Endpoint
	if e.DecoderProfileID == "" && len(e.AspectBindings) != 0 || e.DecoderProfileID != "" && len(e.AspectBindings) != len(profile.Aspects) {
		return invalid("decoder profile and complete aspect bindings must agree")
	}
	if e.Kind != SignalEndpointDCCExtended || e.LinearAddress < MinSignalLinearAddress || e.LinearAddress > MaxSignalLinearAddress {
		return invalid("unsupported endpoint kind or address")
	}
	if len(e.AspectCodes) != len(profile.Aspects) {
		return invalid("endpoint must map every profile aspect exactly once")
	}
	used := make(map[int]bool, len(e.AspectCodes))
	for id, code := range e.AspectCodes {
		if _, found := profile.Aspect(id); !found {
			return invalid("endpoint maps undeclared aspect %q", id)
		}
		if code < MinSignalAspectCode || code > MaxSignalAspectCode || used[code] {
			return invalid("invalid or duplicate hardware code %d", code)
		}
		used[code] = true
	}
	return nil
}

func validateSignalDownstream(d SignalDownstream, profile SignalProfile) error {
	invalid := func(message string) error { return errors.New(message) }
	switch d.Kind {
	case SignalDownstreamSignal:
		if !validSignalID(d.SignalID) || d.Aspect != "" {
			return invalid("downstream signal requires only a signal id")
		}
	case SignalDownstreamTerminal:
		aspect, found := profile.Aspect(d.Aspect)
		if d.SignalID != "" || !found || aspect.Role != SignalRoleStop {
			return invalid("terminal requires only a declared stop aspect")
		}
	default:
		return invalid("explicit downstream signal or terminal is required")
	}
	return nil
}

// SignalState is never embedded in SignalDefinition or persisted as valid
// configuration. Null reports convey an absence of observation/confirmation.
type SignalState struct {
	CalculationRevision uint64                          `json:"calculationRevision,omitempty"`
	OccupancyRevision   uint64                          `json:"occupancyRevision,omitempty"`
	ID                  string                          `json:"id"`
	ComputedAspect      SignalAspectID                  `json:"computedAspect"`
	DesiredAspect       SignalAspectID                  `json:"desiredAspect"`
	CommandedAspect     *SignalAspectID                 `json:"commandedAspect"`
	ReportedAspect      *SignalAspectID                 `json:"reportedAspect"`
	ReportQuality       *station.AccessoryReportQuality `json:"reportQuality"`
	Pending             bool                            `json:"pending"`
	Synchronized        bool                            `json:"synchronized"`
	InhibitedReason     string                          `json:"inhibitedReason,omitempty"`
	Error               *SignalError                    `json:"error"`
}

// SignalError is an operational diagnostic, never a physical confirmation.
type SignalError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type Signal struct {
	Definition SignalDefinition `json:"definition"`
	State      SignalState      `json:"state"`
}

type SignalCommanded struct {
	SignalID string         `json:"signalId"`
	Aspect   SignalAspectID `json:"aspect"`
}
type SignalCommandFailed struct {
	SignalID string         `json:"signalId"`
	Aspect   SignalAspectID `json:"aspect"`
	Reason   string         `json:"reason"`
}
type SignalModeChanged struct {
	SignalID string     `json:"signalId"`
	Mode     SignalMode `json:"mode"`
}

// A committed configuration notification is an invalidation, not an aspect
// command or physical acknowledgment. Request a fresh snapshot or reload GETs.
type SignalConfigurationChanged struct {
	Resource  string `json:"resource"`
	ID        string `json:"id"`
	Operation string `json:"operation"`
}

func NewSignalState(s SignalDefinition, profile SignalProfile) (SignalState, error) {
	normalized, err := NormalizeSignalDefinition(s, profile)
	if err != nil {
		return SignalState{}, err
	}
	return SignalState{ID: normalized.ID, ComputedAspect: normalized.FallbackAspect, DesiredAspect: normalized.FallbackAspect}, nil
}
