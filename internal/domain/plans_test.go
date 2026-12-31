package domain

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/model/topologyfixture"
	"github.com/agm650/TrainPilot-server/internal/model/turnoutfixture"
)

func TestLayoutPlansWithoutPersistence(t *testing.T) {
	for _, layout := range []model.LayoutDefinition{topologyfixture.Simple(), topologyfixture.ThreeWay(), topologyfixture.DoubleSlip(), topologyfixture.SingleSlip()} {
		before, _ := json.Marshal(layout)
		normalized, err := NormalizeLayoutRequest(layout)
		if err != nil {
			t.Fatal(err)
		}
		plan, err := PlanLayoutWrite(model.LayoutDefinition{}, model.EmptyLayoutPresentation(), normalized, true, 16)
		if err != nil {
			t.Fatal(err)
		}
		if len(plan.Layout.Turnouts) != len(layout.Turnouts) {
			t.Fatal("plan lost turnouts")
		}
		after, _ := json.Marshal(layout)
		if string(before) != string(after) {
			t.Fatal("pure plan modified caller request")
		}
	}
}

func TestLayoutPlansPreserveCascadeAndLegacyGuard(t *testing.T) {
	signal := model.SignalDefinition{ID: "s"}
	signal.Placement.TrackSectionID = "removed"
	current := model.LayoutDefinition{TrackSections: []model.TrackSection{{ID: "removed"}}, Signals: []model.SignalDefinition{signal}}
	incoming := model.LayoutDefinition{Signals: []model.SignalDefinition{signal}}
	if got := CascadeSectionSignals(current, incoming, true); len(got.Signals) != 0 {
		t.Fatal("signal on removed section retained")
	}
	if len(incoming.Signals) != 1 {
		t.Fatal("input modified")
	}
	if got := CascadeSectionSignals(current, incoming, false); len(got.Signals) != 1 {
		t.Fatal("merge cascaded signal")
	}
	retired := LayoutRetirements(current.Signals, nil)
	if !reflect.DeepEqual(retired.Effects.DeletedSignalIDs, []string{"s"}) || len(retired.Retiring) != 1 {
		t.Fatal(retired)
	}
	drawing := model.EmptyLayoutPresentation()
	drawing.Signals = []model.LayoutSignalPosition{{SignalID: "s", Anchor: &model.LayoutSignalAnchor{TrackSectionID: "removed"}}}
	if err := GuardLegacyAnchors(current, drawing, incoming, true, 15); !errors.Is(err, ErrSignalAnchorUpgradeRequired) {
		t.Fatal(err)
	}
	if err := GuardLegacyAnchors(current, drawing, incoming, true, 16); err != nil {
		t.Fatal(err)
	}
}

func TestTurnoutCommandPlansRejectStaleDefinitions(t *testing.T) {
	expected, err := model.NormalizeTurnout(turnoutfixture.ThreeWay())
	if err != nil {
		t.Fatal(err)
	}
	plan, err := PlanDeclaredTurnoutCommand(expected, expected, "left")
	if err != nil || plan.Target != "left" || plan.Legacy != "unknown" {
		t.Fatal(plan, err)
	}
	if _, err := PlanDeclaredTurnoutCommand(expected, expected, "missing"); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	changed := expected
	changed.Endpoints = append([]model.AccessoryEndpoint{}, expected.Endpoints...)
	changed.Endpoints[0].LinearAddress++
	if _, err := PlanDeclaredTurnoutCommand(changed, expected, "left"); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err := PlanTurnoutInitialization(changed, expected, "left", false); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	pending := expected
	pending.Pending = true
	if _, err := PlanTurnoutInitialization(pending, expected, "left", true); err != ErrConflict {
		t.Fatal("pending must precede route conflict", err)
	}
	if _, err := PlanTurnoutInitialization(expected, expected, "left", true); !errors.Is(err, ErrRouteConflict) {
		t.Fatal(err)
	}
	plan, err = PlanTurnoutInitialization(expected, expected, "straight", false)
	if err != nil || plan.Legacy != "straight" {
		t.Fatal(plan, err)
	}
}

func TestInitializationNilPreservesAndEmptyClears(t *testing.T) {
	turnout, err := model.NormalizeTurnout(turnoutfixture.ThreeWay())
	if err != nil {
		t.Fatal(err)
	}
	previous := []model.TurnoutInitializationStep{{EndpointID: "A", Position: model.AccessoryPosition1}, {EndpointID: "B", Position: model.AccessoryPosition1}}
	got, err := PreserveTurnoutInitialization(turnout, previous)
	if err != nil || !reflect.DeepEqual(got.InitializationSequence, previous) {
		t.Fatal(got, err)
	}
	turnout.InitializationSequence = []model.TurnoutInitializationStep{}
	got, err = PreserveTurnoutInitialization(turnout, previous)
	if err != nil || got.InitializationSequence == nil || len(got.InitializationSequence) != 0 {
		t.Fatal(got, err)
	}
}

func TestImportCurrentStatePreconditionsWithoutPersistence(t *testing.T) {
	turnout := turnoutfixture.Simple()
	if err := ValidatePendingTurnoutConfiguration([]string{turnout.ID}, []model.Turnout{turnout}, false); !errors.Is(err, ErrTurnoutConfigurationPending) {
		t.Fatal(err)
	}
	if err := ValidatePendingTurnoutConfiguration([]string{"other"}, []model.Turnout{turnout}, false); err != nil {
		t.Fatal(err)
	}
	if err := ValidatePendingTurnoutConfiguration([]string{"other"}, nil, true); !errors.Is(err, ErrTurnoutConfigurationPending) {
		t.Fatal(err)
	}
	owners := []TurnoutAddressOwner{{TurnoutID: "other", LinearAddress: turnout.Endpoints[0].LinearAddress}}
	if err := ValidateExistingTurnoutAddressOwnership(owners, []model.Turnout{turnout}); !errors.Is(err, ErrAccessoryAddressConflict) {
		t.Fatal(err)
	}
	owners[0].TurnoutID = turnout.ID
	if err := ValidateExistingTurnoutAddressOwnership(owners, []model.Turnout{turnout}); err != nil {
		t.Fatal(err)
	}
	for _, replace := range []bool{false, true} {
		plan := PlanBlockMemberships(model.LayoutDefinition{Blocks: []model.BlockDefinition{{ID: "included"}}}, replace)
		if err := plan.ValidateOwner("track section", "section", "included", true); err != nil {
			t.Fatal(err)
		}
		err := plan.ValidateOwner("turnout", "t", "omitted", true)
		if (err != nil) != !replace {
			t.Fatal(replace, err)
		}
	}
}
