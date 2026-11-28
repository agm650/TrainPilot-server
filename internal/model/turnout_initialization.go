package model

import "fmt"

type TurnoutInitializationStep struct {
	EndpointID  string            `json:"endpointId"`
	Position    AccessoryPosition `json:"position"`
	WaitAfterMS int               `json:"waitAfterMs,omitempty"`
}

// Every post-step subcube of possible logical endpoint values must be contained
// in the declared valid vectors. Counting matching unique vectors proves this
// without enumerating 2^N states. Initial unknown values are never assumed free.
func ValidateTurnoutInitialization(t Turnout) error {
	invalid := func(message string) error {
		return &TurnoutValidationError{Code: "turnout_initialization_invalid", TurnoutID: t.ID, Message: message}
	}
	if len(t.InitializationSequence) == 0 {
		return nil
	}
	if len(t.InitializationSequence) > 128 {
		return invalid("initialization sequence exceeds 128 steps")
	}
	endpoints := map[string]bool{}
	for _, e := range t.Endpoints {
		endpoints[e.ID] = true
	}
	fixed := map[string]AccessoryPosition{}
	for i, step := range t.InitializationSequence {
		if !endpoints[step.EndpointID] || !step.Position.Valid() || step.WaitAfterMS < 0 || step.WaitAfterMS > 60000 {
			return invalid(fmt.Sprintf("invalid initialization step %d", i+1))
		}
		fixed[step.EndpointID] = step.Position
		remaining := len(endpoints) - len(fixed)
		covered := 0
		for _, p := range t.Positions {
			match := true
			for id, value := range fixed {
				if p.Endpoints[id] != value {
					match = false
					break
				}
			}
			if match {
				covered++
			}
		}
		if remaining >= 63 || uint64(covered) != (uint64(1)<<uint(remaining)) {
			return invalid(fmt.Sprintf("step %d may produce an undeclared endpoint combination", i+1))
		}
	}
	if len(fixed) != len(endpoints) {
		return invalid("initialization must assign every endpoint")
	}
	return nil
}

func (t Turnout) InitializationAnchor() string {
	fixed := map[string]AccessoryPosition{}
	for _, step := range t.InitializationSequence {
		fixed[step.EndpointID] = step.Position
	}
	if len(fixed) != len(t.Endpoints) {
		return ""
	}
	for _, p := range t.Positions {
		match := true
		for id, value := range fixed {
			if p.Endpoints[id] != value {
				match = false
				break
			}
		}
		if match {
			return p.ID
		}
	}
	return ""
}
