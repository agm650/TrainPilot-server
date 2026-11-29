package model

import "fmt"

func validateSignalRuleReferences(layout LayoutDefinition, d SignalDefinition, p SignalProfile, signals map[string]SignalDefinition, profiles map[string]SignalProfile) error {
	blocks := map[string]bool{}
	routes := map[string]RouteDefinition{}
	turnouts := map[string]Turnout{}
	for _, b := range layout.Blocks {
		blocks[b.ID] = true
	}
	for _, r := range layout.Routes {
		routes[r.ID] = r
	}
	for _, t := range layout.Turnouts {
		turnouts[t.ID] = t
	}
	bound := map[string]bool{}
	for _, binding := range d.Routes {
		bound[binding.RouteID] = true
	}
	return WalkSignalConditions(p.SelectionRules, func(c SignalCondition) error {
		t := SignalConditionTarget{}
		if c.Target != nil {
			t = *c.Target
		}
		if t.BlockID != "" && !blocks[t.BlockID] {
			return fmt.Errorf("condition references missing block %q", t.BlockID)
		}
		if t.RouteID != "" && (!bound[t.RouteID] || routes[t.RouteID].ID == "") {
			return fmt.Errorf("condition route must be bound to the signal")
		}
		if c.Type == "path.direction" && !bound[c.Equals] {
			return fmt.Errorf("direction condition must name a bound route")
		}
		if t.TurnoutID != "" {
			turnout, found := turnouts[t.TurnoutID]
			if !found {
				return fmt.Errorf("condition turnout is missing")
			}
			if _, found := turnout.Position(c.Equals); !found {
				return fmt.Errorf("condition turnout position is missing")
			}
			declared := false
			for routeID := range bound {
				_, exists := routes[routeID].TurnoutStates[t.TurnoutID]
				declared = declared || exists
			}
			if !declared {
				return fmt.Errorf("condition turnout must belong to a bound route for fresh observations")
			}
		}
		if t.SignalID != "" {
			other, found := signals[t.SignalID]
			if !found || other.ID == d.ID {
				return fmt.Errorf("condition signal must exist and differ from itself")
			}
			if c.Type == "signal.aspect" {
				if _, found := profiles[other.ProfileID].Aspect(SignalAspectID(c.Equals)); !found {
					return fmt.Errorf("condition aspect is missing")
				}
			}
		}
		if c.Type == "operator.request" {
			if _, found := p.Aspect(SignalAspectID(c.Equals)); !found {
				return fmt.Errorf("operator request aspect is missing")
			}
		}
		return nil
	})
}

func validateSignalRuleCycles(signals map[string]SignalDefinition, profiles map[string]SignalProfile) error {
	for id, d := range signals {
		if profiles[d.ProfileID].SelectionRules == nil {
			continue
		}
		active := map[string]bool{}
		done := map[string]bool{}
		var visit func(string) error
		visit = func(current string) error {
			if active[current] {
				return &SignalLayoutValidationError{SignalID: id, Message: "cyclic signal condition dependency"}
			}
			if done[current] {
				return nil
			}
			active[current] = true
			v := signals[current]
			deps := []string{}
			if v.Downstream.SignalID != "" {
				deps = append(deps, v.Downstream.SignalID)
			}
			for _, b := range v.Routes {
				if b.Downstream.SignalID != "" {
					deps = append(deps, b.Downstream.SignalID)
				}
			}
			_ = WalkSignalConditions(profiles[v.ProfileID].SelectionRules, func(c SignalCondition) error {
				if c.Target != nil && c.Target.SignalID != "" {
					deps = append(deps, c.Target.SignalID)
				}
				return nil
			})
			for _, dep := range deps {
				if err := visit(dep); err != nil {
					return err
				}
			}
			active[current] = false
			done[current] = true
			return nil
		}
		if err := visit(id); err != nil {
			return err
		}
	}
	return nil
}
