package model

import (
	"encoding/json"
	"fmt"
)

const (
	SignalRuleSetDeclarative = "declarative-v1"
	MaxSignalRules           = 64
	MaxSignalConditionNodes  = 256
	MaxSignalConditionDepth  = 8
	MaxSignalBlockOffset     = 16
)

type SignalSelectionRules struct {
	SchemaVersion    int                   `json:"schemaVersion"`
	FallbackAspectID SignalAspectID        `json:"fallbackAspectId"`
	Rules            []SignalSelectionRule `json:"rules"`
}

type SignalSelectionRule struct {
	ID       string          `json:"id"`
	When     SignalCondition `json:"when"`
	AspectID SignalAspectID  `json:"aspectId"`
}

// Exactly one expression operator or typed predicate is allowed per node.
type SignalCondition struct {
	All        []SignalCondition      `json:"all,omitempty"`
	Any        []SignalCondition      `json:"any,omitempty"`
	Not        *SignalCondition       `json:"not,omitempty"`
	Type       string                 `json:"type,omitempty"`
	Target     *SignalConditionTarget `json:"target,omitempty"`
	Equals     string                 `json:"equals,omitempty"`
	DurationMS int                    `json:"durationMs,omitempty"`
	Condition  *SignalCondition       `json:"condition,omitempty"`
}

type SignalConditionTarget struct {
	Offset    *int   `json:"offset,omitempty"`
	BlockID   string `json:"blockId,omitempty"`
	RouteID   string `json:"routeId,omitempty"`
	TurnoutID string `json:"turnoutId,omitempty"`
	SignalID  string `json:"signalId,omitempty"`
}

// The server owns only this bounded envelope. Payload semantics belong to clients.
type SignalClientPresentation struct {
	Schema string          `json:"schema"`
	Data   json.RawMessage `json:"data"`
}

func ValidateSignalSelectionRules(p SignalProfile) error {
	r := p.SelectionRules
	invalid := func(message string) error { return fmt.Errorf("%w: %s", ErrInvalidSignalProfile, message) }
	if r == nil {
		return invalid("declarative-v1 requires selectionRules")
	}
	if r.SchemaVersion != 1 || len(r.Rules) == 0 || len(r.Rules) > MaxSignalRules || r.FallbackAspectID != p.FallbackAspect {
		return invalid("invalid rule version, count or fallback")
	}
	ids := map[string]bool{}
	nodes := 0
	for _, rule := range r.Rules {
		aspect, found := p.Aspect(rule.AspectID)
		if !validSignalID(rule.ID) || ids[rule.ID] || !found || aspect.ManualOnly {
			return invalid("rules require unique IDs and declared automatic aspects")
		}
		ids[rule.ID] = true
		if err := validateSignalCondition(rule.When, 0, &nodes); err != nil {
			return invalid(err.Error())
		}
	}
	return nil
}

func validateSignalCondition(c SignalCondition, depth int, nodes *int) error {
	(*nodes)++
	if depth >= MaxSignalConditionDepth || *nodes > MaxSignalConditionNodes {
		return fmt.Errorf("condition complexity limit exceeded")
	}
	operators := 0
	if c.All != nil {
		operators++
	}
	if c.Any != nil {
		operators++
	}
	if c.Not != nil {
		operators++
	}
	if c.Type != "" {
		operators++
	}
	if operators != 1 {
		return fmt.Errorf("a condition requires exactly one operator or predicate")
	}
	if c.Type == "" {
		if c.Target != nil || c.Equals != "" || c.Condition != nil || c.DurationMS != 0 {
			return fmt.Errorf("expression cannot contain predicate fields")
		}
		children := c.All
		if c.Any != nil {
			children = c.Any
		}
		if c.Not != nil {
			children = []SignalCondition{*c.Not}
		}
		if len(children) == 0 {
			return fmt.Errorf("empty condition expression")
		}
		for _, child := range children {
			if err := validateSignalCondition(child, depth+1, nodes); err != nil {
				return err
			}
		}
		return nil
	}
	t := SignalConditionTarget{}
	if c.Target != nil {
		t = *c.Target
	}
	count := 0
	if t.Offset != nil {
		count++
		if *t.Offset < 0 || *t.Offset > MaxSignalBlockOffset {
			return fmt.Errorf("invalid relative block offset")
		}
	}
	for _, id := range []string{t.BlockID, t.RouteID, t.TurnoutID, t.SignalID} {
		if id != "" {
			count++
			if !validSignalID(id) {
				return fmt.Errorf("invalid condition target")
			}
		}
	}
	if count > 1 {
		return fmt.Errorf("condition target must identify one resource")
	}
	boolean := c.Equals == "true" || c.Equals == "false"
	valid := false
	switch c.Type {
	case "block.occupancy":
		valid = count == 1 && (t.Offset != nil || t.BlockID != "") && OccupancyState(c.Equals).Valid()
	case "data.validity":
		valid = count == 1 && (t.Offset != nil || t.BlockID != "") && (c.Equals == "known" || c.Equals == "unknown")
	case "route.state":
		valid = (count == 0 || t.RouteID != "") && (c.Equals == "active" || c.Equals == "reserved" || c.Equals == "idle")
	case "route.established", "route.conflict":
		valid = (count == 0 || t.RouteID != "") && boolean
	case "turnout.position":
		valid = t.TurnoutID != "" && c.Equals != ""
	case "signal.aspect":
		valid = t.SignalID != "" && validSignalID(c.Equals)
	case "signal.role":
		valid = t.SignalID != "" && SignalAspectRole(c.Equals).Valid()
	case "path.direction":
		valid = count == 0 && validSignalID(c.Equals)
	case "path.end":
		valid = count == 0 && boolean
	case "station.availability":
		valid = count == 0 && boolean
	case "operation.mode":
		valid = count == 0 && (c.Equals == "manual" || c.Equals == "automatic")
	case "operator.request":
		valid = count == 0 && validSignalID(c.Equals)
	case "condition.stable":
		valid = count == 0 && c.Equals == "" && c.DurationMS > 0 && c.DurationMS <= 60000 && c.Condition != nil
		if valid {
			if err := validateSignalCondition(*c.Condition, depth+1, nodes); err != nil {
				return err
			}
			return WalkSignalConditions(&SignalSelectionRules{Rules: []SignalSelectionRule{{When: *c.Condition}}}, func(child SignalCondition) error {
				if child.Type == "operator.request" {
					return fmt.Errorf("operator.request must be outside condition.stable")
				}
				return nil
			})
		}
	}
	if !valid || c.Condition != nil || c.DurationMS != 0 {
		return fmt.Errorf("invalid or unsupported condition predicate %q", c.Type)
	}
	return nil
}

func WalkSignalConditions(r *SignalSelectionRules, visit func(SignalCondition) error) error {
	var walk func(SignalCondition) error
	walk = func(c SignalCondition) error {
		if err := visit(c); err != nil {
			return err
		}
		for _, child := range c.All {
			if err := walk(child); err != nil {
				return err
			}
		}
		for _, child := range c.Any {
			if err := walk(child); err != nil {
				return err
			}
		}
		if c.Not != nil {
			if err := walk(*c.Not); err != nil {
				return err
			}
		}
		if c.Condition != nil {
			return walk(*c.Condition)
		}
		return nil
	}
	if r != nil {
		for _, rule := range r.Rules {
			if err := walk(rule.When); err != nil {
				return err
			}
		}
	}
	return nil
}
