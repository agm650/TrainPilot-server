package model

import (
	"encoding/json"
	"testing"
)

func testRuleProfile() SignalProfile {
	zero := 0
	return SignalProfile{ID: "generic", Name: "Generic", RuleSetID: SignalRuleSetDeclarative, FallbackAspect: "stop", Aspects: []SignalAspect{{ID: "stop", Name: "Stop", Role: SignalRoleStop}, {ID: "clear", Name: "Clear", Role: SignalRoleProceed}}, SelectionRules: &SignalSelectionRules{SchemaVersion: 1, FallbackAspectID: "stop", Rules: []SignalSelectionRule{{ID: "free", AspectID: "clear", When: SignalCondition{Type: "block.occupancy", Target: &SignalConditionTarget{Offset: &zero}, Equals: "free"}}}}}
}

func TestDeclarativeProfileSupportsBusinessOnlyAndOpaquePresentation(t *testing.T) {
	p := testRuleProfile()
	p.ClientPresentation = &SignalClientPresentation{Schema: "example/signals/v1", Data: json.RawMessage(`{"aspects":{"clear":{"animation":"client-owned"}}}`)}
	if err := ValidateSignalProfile(p); err != nil {
		t.Fatal(err)
	}
	copy := NormalizeSignalProfile(p)
	*copy.SelectionRules.Rules[0].When.Target.Offset = 3
	copy.ClientPresentation.Data[0] = '['
	if *p.SelectionRules.Rules[0].When.Target.Offset != 0 || p.ClientPresentation.Data[0] != '{' {
		t.Fatal("mutable profile metadata is aliased")
	}
}

func TestDeclarativeProfileRejectsInvalidRules(t *testing.T) {
	for _, kind := range []string{"version", "fallback", "aspect", "duplicate", "unknown-type", "empty-all", "mixed", "negative-offset", "ambiguous-target", "depth", "nodes", "duration", "stable-request", "visual", "reserved-owner"} {
		t.Run(kind, func(t *testing.T) {
			p := NormalizeSignalProfile(testRuleProfile())
			r := p.SelectionRules
			switch kind {
			case "version":
				r.SchemaVersion = 2
			case "fallback":
				r.FallbackAspectID = "clear"
			case "aspect":
				r.Rules[0].AspectID = "missing"
			case "duplicate":
				r.Rules = append(r.Rules, r.Rules[0])
			case "unknown-type":
				r.Rules[0].When.Type = "javascript"
			case "empty-all":
				r.Rules[0].When = SignalCondition{All: []SignalCondition{}}
			case "mixed":
				r.Rules[0].When.All = []SignalCondition{{Type: "station.availability", Equals: "true"}}
			case "negative-offset":
				*r.Rules[0].When.Target.Offset = -1
			case "ambiguous-target":
				r.Rules[0].When.Target.BlockID = "other"
			case "depth":
				c := r.Rules[0].When
				for i := 0; i < MaxSignalConditionDepth; i++ {
					child := c
					c = SignalCondition{Not: &child}
				}
				r.Rules[0].When = c
			case "nodes":
				children := make([]SignalCondition, MaxSignalConditionNodes+1)
				for i := range children {
					children[i] = r.Rules[0].When
				}
				r.Rules[0].When = SignalCondition{All: children}
			case "duration":
				child := r.Rules[0].When
				r.Rules[0].When = SignalCondition{Type: "condition.stable", DurationMS: 60001, Condition: &child}
			case "stable-request":
				child := SignalCondition{All: []SignalCondition{{Type: "operator.request", Equals: "clear"}}}
				r.Rules[0].When = SignalCondition{Type: "condition.stable", DurationMS: 500, Condition: &child}
			case "visual":
				p.ClientPresentation = &SignalClientPresentation{Schema: "x", Data: json.RawMessage(`invalid`)}
			case "reserved-owner":
				p.ID = SignalInstanceProfileID("s")
			}
			if ValidateSignalProfile(p) == nil {
				t.Fatal("invalid declarative profile accepted")
			}
		})
	}
}

func TestDeclarativeRuleReferencesAndCycles(t *testing.T) {
	l := signalLineLayout()
	p := testRuleProfile()
	l.SignalProfiles = append(l.SignalProfiles, p)
	l.Signals[0].ProfileID = p.ID
	l.Signals[0].FallbackAspect = "stop"
	l.Signals[0].Endpoint.AspectCodes = map[SignalAspectID]int{"stop": 0, "clear": 17}
	if err := ValidateSignalDefinitions(l); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"missing-block", "missing-route", "missing-turnout", "self", "missing-signal", "cycle"} {
		t.Run(kind, func(t *testing.T) {
			bad := l
			bad.SignalProfiles = append([]SignalProfile{}, l.SignalProfiles...)
			q := NormalizeSignalProfile(p)
			c := SignalCondition{Type: "signal.role", Target: &SignalConditionTarget{SignalID: "b"}, Equals: "stop"}
			switch kind {
			case "missing-block":
				c = SignalCondition{Type: "block.occupancy", Target: &SignalConditionTarget{BlockID: "absent"}, Equals: "free"}
			case "missing-route":
				c = SignalCondition{Type: "route.state", Target: &SignalConditionTarget{RouteID: "absent"}, Equals: "active"}
			case "missing-turnout":
				c = SignalCondition{Type: "turnout.position", Target: &SignalConditionTarget{TurnoutID: "absent"}, Equals: "straight"}
			case "self":
				c.Target.SignalID = "a"
			case "missing-signal":
				c.Target.SignalID = "absent"
			case "cycle":
				bad.Signals = append([]SignalDefinition{}, l.Signals...)
				bad.Signals[1].Downstream = SignalDownstream{Kind: SignalDownstreamSignal, SignalID: "a"}
			}
			q.SelectionRules.Rules[0].When = c
			bad.SignalProfiles[len(bad.SignalProfiles)-1] = q
			if ValidateSignalDefinitions(bad) == nil {
				t.Fatal("invalid rule reference accepted")
			}
		})
	}
}

func TestSignalRuleCyclesIncludeConditionAndDownstreamDependencies(t *testing.T) {
	p := testRuleProfile()
	p.SelectionRules.Rules[0].When = SignalCondition{Type: "signal.role", Target: &SignalConditionTarget{SignalID: "b"}, Equals: "stop"}
	signals := map[string]SignalDefinition{
		"a": {ID: "a", ProfileID: p.ID},
		"b": {ID: "b", ProfileID: "legacy", Downstream: SignalDownstream{Kind: SignalDownstreamSignal, SignalID: "a"}},
	}
	profiles := map[string]SignalProfile{p.ID: p}
	if validateSignalRuleCycles(signals, profiles) == nil {
		t.Fatal("mixed rule/downstream cycle accepted")
	}
	b := signals["b"]
	b.Downstream = SignalDownstream{Kind: SignalDownstreamTerminal, Aspect: "stop"}
	signals["b"] = b
	if err := validateSignalRuleCycles(signals, profiles); err != nil {
		t.Fatal("acyclic condition rejected", err)
	}
}
