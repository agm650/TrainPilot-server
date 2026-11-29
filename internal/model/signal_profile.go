package model

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
)

const MaxSignalLights = 9

type SignalAspectID string
type SignalAspectRole string

const (
	SignalRoleStop    SignalAspectRole = "stop"
	SignalRoleCaution SignalAspectRole = "caution"
	SignalRoleProceed SignalAspectRole = "proceed"
	SignalRoleOther   SignalAspectRole = "other"
)

func (r SignalAspectRole) Valid() bool {
	return r == SignalRoleStop || r == SignalRoleCaution || r == SignalRoleProceed || r == SignalRoleOther
}

type SignalLightState string

const (
	SignalLightOff      SignalLightState = "off"
	SignalLightOn       SignalLightState = "on"
	SignalLightFlashing SignalLightState = "flashing"
)

func (s SignalLightState) Valid() bool {
	return s == SignalLightOff || s == SignalLightOn || s == SignalLightFlashing
}

// The BAL ruleset uses roles, never country-specific aspect identifiers.
const SignalRuleSetBAL3 = "bal-3"

// Shunting requires a new explicit manual request after any restriction.
const SignalRuleSetShunting2 = "shunting-2"

const SignalRuleSetDirection3 = "direction-3"

const SignalRuleSetProtectedBAL4 = "bal-protected-4"

func (p SignalProfile) SupportsAutomatic() bool {
	return p.RuleSetID == SignalRuleSetBAL3 || p.RuleSetID == SignalRuleSetDirection3 || p.RuleSetID == SignalRuleSetProtectedBAL4 || p.RuleSetID == SignalRuleSetDeclarative
}

// The protective stop and the block-occupancy stop remain distinct. This is
// explicit ruleset semantics, independent of national names and hardware codes.
func (p SignalProfile) OccupiedBlockAspect() SignalAspectID {
	if p.RuleSetID == SignalRuleSetProtectedBAL4 {
		for _, aspect := range p.Aspects {
			if aspect.Role == SignalRoleStop && aspect.ID != p.FallbackAspect {
				return aspect.ID
			}
		}
	}
	return p.FallbackAspect
}

type SignalTarget struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

type SignalLightDefinition struct {
	ID       string               `json:"id"`
	TargetID string               `json:"targetId"`
	Color    string               `json:"color"`
	Position *SignalLightPosition `json:"position,omitempty"`
}

// Position uses local coordinates within the light's target, not layout units.
type SignalLightPosition struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type SignalLightIndication struct {
	LightID string           `json:"lightId"`
	State   SignalLightState `json:"state"`
}

// Indications are sparse: an omitted light is off; an empty list is dark.
// Flashing is representable here, independently from driver/rendering support.
type SignalAspect struct {
	ManualOnly  bool                    `json:"manualOnly,omitempty"`
	ID          SignalAspectID          `json:"id"`
	Name        string                  `json:"name"`
	Role        SignalAspectRole        `json:"role"`
	Indications []SignalLightIndication `json:"indications"`
}

type SignalProfile struct {
	OwnerSignalID      string                    `json:"ownerSignalId,omitempty"`
	SourceProfileID    string                    `json:"sourceProfileId,omitempty"`
	SelectionRules     *SignalSelectionRules     `json:"selectionRules,omitempty"`
	ClientPresentation *SignalClientPresentation `json:"clientPresentation,omitempty"`
	ID                 string                    `json:"id"`
	Name               string                    `json:"name"`
	RuleSetID          string                    `json:"ruleSetId,omitempty"`
	FallbackAspect     SignalAspectID            `json:"fallbackAspect"`
	Targets            []SignalTarget            `json:"targets"`
	Lights             []SignalLightDefinition   `json:"lights"`
	Aspects            []SignalAspect            `json:"aspects"`
}

func SignalInstanceProfileID(signalID string) string {
	return "signal-instance:" + hex.EncodeToString([]byte(signalID))
}

func (p SignalProfile) Aspect(id SignalAspectID) (SignalAspect, bool) {
	for _, aspect := range p.Aspects {
		if aspect.ID == id {
			return aspect, true
		}
	}
	return SignalAspect{}, false
}

// AspectForRole only resolves an unambiguous role. Manual profiles may define
// several aspects with the same role; a ruleset must handle that explicitly.
func (p SignalProfile) AspectForRole(role SignalAspectRole) (SignalAspect, bool) {
	var result SignalAspect
	found := false
	for _, aspect := range p.Aspects {
		if aspect.Role == role {
			if found {
				return SignalAspect{}, false
			}
			result, found = aspect, true
		}
	}
	return result, found
}

// NormalizeSignalProfile owns its slices and supplies JSON [] for empty lists.
func NormalizeSignalProfile(p SignalProfile) SignalProfile {
	if p.SelectionRules != nil {
		data, _ := json.Marshal(p.SelectionRules)
		var rules SignalSelectionRules
		_ = json.Unmarshal(data, &rules)
		p.SelectionRules = &rules
	}
	if p.ClientPresentation != nil {
		visual := *p.ClientPresentation
		visual.Data = append(json.RawMessage(nil), visual.Data...)
		p.ClientPresentation = &visual
	}
	p.Targets = append([]SignalTarget{}, p.Targets...)
	p.Lights = append([]SignalLightDefinition{}, p.Lights...)
	for i, light := range p.Lights {
		if light.Position != nil {
			position := *light.Position
			p.Lights[i].Position = &position
		}
	}
	aspects := make([]SignalAspect, 0, len(p.Aspects))
	for _, aspect := range p.Aspects {
		aspect.Indications = append([]SignalLightIndication{}, aspect.Indications...)
		aspects = append(aspects, aspect)
	}
	p.Aspects = aspects
	return p
}

var ErrInvalidSignalProfile = errors.New("invalid signal profile")

func ValidateSignalProfile(p SignalProfile) error {
	invalid := func(format string, args ...any) error {
		return fmt.Errorf("%w: %s", ErrInvalidSignalProfile, fmt.Sprintf(format, args...))
	}
	if !validSignalID(p.ID) || strings.TrimSpace(p.Name) == "" {
		return invalid("id and name are required")
	}
	if p.OwnerSignalID != "" && (!validSignalID(p.OwnerSignalID) || p.ID != SignalInstanceProfileID(p.OwnerSignalID)) || p.OwnerSignalID == "" && strings.HasPrefix(p.ID, "signal-instance:") {
		return invalid("invalid owned profile identity")
	}
	if p.SourceProfileID != "" && (!validSignalID(p.SourceProfileID) || p.OwnerSignalID == "") {
		return invalid("source profile requires an owner")
	}
	if p.ClientPresentation != nil && (!validSignalID(p.ClientPresentation.Schema) || len(p.ClientPresentation.Schema) > 128 || len(p.ClientPresentation.Data) > 65536 || !json.Valid(p.ClientPresentation.Data)) {
		return invalid("invalid client presentation envelope")
	}
	businessOnly := len(p.Targets) == 0 && len(p.Lights) == 0
	if !businessOnly && (len(p.Targets) == 0 || len(p.Lights) == 0 || len(p.Lights) > MaxSignalLights) {
		return invalid("a profile requires targets and 1..%d lights", MaxSignalLights)
	}
	targets := make(map[string]bool, len(p.Targets))
	for _, target := range p.Targets {
		if !validSignalID(target.ID) || targets[target.ID] {
			return invalid("invalid or duplicate target %q", target.ID)
		}
		targets[target.ID] = true
	}
	lights := make(map[string]bool, len(p.Lights))
	usedTargets := make(map[string]bool)
	for _, light := range p.Lights {
		if !validSignalID(light.ID) || lights[light.ID] || !targets[light.TargetID] || !validLayoutColor(light.Color) {
			return invalid("invalid light %q or target/color reference", light.ID)
		}
		if pos := light.Position; pos != nil && (math.IsNaN(pos.X) || math.IsInf(pos.X, 0) || math.IsNaN(pos.Y) || math.IsInf(pos.Y, 0)) {
			return invalid("invalid position for light %q", light.ID)
		}
		lights[light.ID] = true
		usedTargets[light.TargetID] = true
	}
	if len(usedTargets) != len(targets) {
		return invalid("each target must contain a light")
	}
	aspects := make(map[SignalAspectID]bool, len(p.Aspects))
	for _, aspect := range p.Aspects {
		if !validSignalID(string(aspect.ID)) || strings.TrimSpace(aspect.Name) == "" || aspects[aspect.ID] || !aspect.Role.Valid() {
			return invalid("invalid or duplicate aspect %q", aspect.ID)
		}
		aspects[aspect.ID] = true
		if aspect.ManualOnly && aspect.Role != SignalRoleOther {
			return invalid("manual-only aspects must use the other role")
		}
		seen := make(map[string]bool, len(aspect.Indications))
		for _, indication := range aspect.Indications {
			if !lights[indication.LightID] || seen[indication.LightID] || !indication.State.Valid() {
				return invalid("invalid indication %q in aspect %q", indication.LightID, aspect.ID)
			}
			seen[indication.LightID] = true
		}
	}
	fallback, found := p.Aspect(p.FallbackAspect)
	if !found || fallback.Role != SignalRoleStop {
		return invalid("fallback must be a declared stop aspect")
	}
	switch p.RuleSetID {
	case "": // Custom manual profiles do not inherit an automatic ruleset.
	case SignalRuleSetDeclarative:
		if err := ValidateSignalSelectionRules(p); err != nil {
			return err
		}
	case SignalRuleSetProtectedBAL4:
		stops := 0
		for _, aspect := range p.Aspects {
			if aspect.ManualOnly {
				return invalid("bal-protected-4 requires four automatic aspects")
			}
			if aspect.Role == SignalRoleStop {
				stops++
			}
		}
		if len(p.Aspects) != 4 || stops != 2 {
			return invalid("bal-protected-4 requires two distinct stop aspects")
		}
		for _, role := range []SignalAspectRole{SignalRoleCaution, SignalRoleProceed} {
			if _, found := p.AspectForRole(role); !found {
				return invalid("bal-protected-4 requires one unambiguous %q aspect", role)
			}
		}
	case SignalRuleSetDirection3:
		stop, directions := 0, 0
		for _, aspect := range p.Aspects {
			if aspect.ManualOnly {
				return invalid("direction-3 aspects must be available to its ruleset")
			}
			switch aspect.Role {
			case SignalRoleStop:
				stop++
			case SignalRoleOther:
				directions++
			default:
				return invalid("direction indications cannot use movement roles")
			}
		}
		if stop != 1 || directions != 3 {
			return invalid("direction-3 requires one dark fallback and three direction indications")
		}
		if len(fallback.Indications) != 0 {
			return invalid("direction-3 fallback must be dark")
		}
	case SignalRuleSetShunting2:
		if len(p.Aspects) != 2 {
			return invalid("shunting-2 requires exactly two aspects")
		}
		for _, role := range []SignalAspectRole{SignalRoleStop, SignalRoleProceed} {
			if _, found := p.AspectForRole(role); !found {
				return invalid("shunting-2 requires one unambiguous %q aspect", role)
			}
		}
	case SignalRuleSetBAL3:
		automatic := 0
		for _, aspect := range p.Aspects {
			if !aspect.ManualOnly {
				automatic++
			}
		}
		if automatic != 3 {
			return invalid("bal-3 requires exactly three automatic aspects")
		}
		for _, role := range []SignalAspectRole{SignalRoleStop, SignalRoleCaution, SignalRoleProceed} {
			if _, found := p.AspectForRole(role); !found {
				return invalid("bal-3 requires one unambiguous %q aspect", role)
			}
		}
	default:
		return invalid("unsupported ruleset %q", p.RuleSetID)
	}
	if p.RuleSetID != SignalRuleSetDeclarative && p.SelectionRules != nil {
		return invalid("selectionRules require declarative-v1")
	}
	return nil
}

func validSignalID(value string) bool {
	return value != "" && strings.TrimSpace(value) == value
}
