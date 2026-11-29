package store

import (
	"context"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/sqlite"
)

func validateStoredSignalLayout(ctx context.Context, tx *sqlite.Tx, profiles []model.SignalProfile, signals []model.SignalDefinition) error {
	if len(signals) == 0 {
		return nil
	}
	layout, err := layoutPresentationResources(ctx, tx)
	if err != nil {
		return err
	}
	layout.SignalProfiles = profiles
	layout.SignalDecoderProfiles, err = readSignalDecoderProfiles(ctx, tx)
	if err != nil {
		return err
	}
	layout.Signals = signals
	return model.ValidateSignalDefinitions(layout)
}
