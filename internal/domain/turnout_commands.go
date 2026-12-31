package domain

import (
	"fmt"
	"reflect"

	"github.com/agm650/TrainPilot-server/internal/model"
)

// TurnoutCommandDefinitionEqual excludes runtime observations and targets.
func TurnoutCommandDefinitionEqual(a, b model.Turnout) bool {
	return a.ID == b.ID && a.Kind == b.Kind && reflect.DeepEqual(a.Endpoints, b.Endpoints) && reflect.DeepEqual(a.Positions, b.Positions) && reflect.DeepEqual(a.InitializationSequence, b.InitializationSequence)
}

type TurnoutCommandPlan struct{ Target, Legacy string }

func PlanDeclaredTurnoutCommand(current, expected model.Turnout, position string) (TurnoutCommandPlan, error) {
	if !TurnoutCommandDefinitionEqual(current, expected) {
		return TurnoutCommandPlan{}, fmt.Errorf("%w: turnout definition changed before command preparation", ErrConflict)
	}
	if _, ok := current.Position(position); !ok {
		return TurnoutCommandPlan{}, fmt.Errorf("%w: turnout position is no longer declared", ErrConflict)
	}
	legacy := position
	if legacy != "straight" && legacy != "diverging" {
		legacy = "unknown"
	}
	return TurnoutCommandPlan{Target: position, Legacy: legacy}, nil
}

func ValidateInitializationDefinition(current, expected model.Turnout) error {
	if current.Pending || !TurnoutCommandDefinitionEqual(current, expected) {
		return ErrConflict
	}
	return nil
}

func PlanTurnoutInitialization(current, expected model.Turnout, target string, routeLocked bool) (TurnoutCommandPlan, error) {
	if err := ValidateInitializationDefinition(current, expected); err != nil {
		return TurnoutCommandPlan{}, err
	}
	if routeLocked {
		return TurnoutCommandPlan{}, fmt.Errorf("%w: turnout belongs to an established route", ErrRouteConflict)
	}
	legacy := target
	if legacy != "straight" && legacy != "diverging" {
		legacy = "unknown"
	}
	return TurnoutCommandPlan{Target: target, Legacy: legacy}, nil
}

func PreserveTurnoutInitialization(turnout model.Turnout, previous []model.TurnoutInitializationStep) (model.Turnout, error) {
	if turnout.InitializationSequence == nil {
		turnout.InitializationSequence = previous
	}
	return turnout, model.ValidateTurnout(turnout)
}
