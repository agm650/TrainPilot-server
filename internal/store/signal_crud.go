package store

import (
	"context"
	"fmt"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/sqlite"
)

// Creation must never upsert an existing identifier. Updates must never create
// one. The existence check and complete layout validation share the transaction.
func (s *Store) writeSignalResource(ctx context.Context, table, id string, create bool, write func(*sqlite.Tx) error) error {
	if table != "signals" && table != "signal_profiles" && table != "signal_decoder_profiles" {
		return ErrConflict
	}
	return signalStoreError(s.DB.WithTransaction(ctx, func(tx *sqlite.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT 1 FROM "+table+" WHERE id=?", id)
		if err != nil {
			return err
		}
		exists := rows.Next()
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		if create && exists {
			return fmt.Errorf("%w: identifier already exists", ErrConflict)
		}
		if !create && !exists {
			return ErrNotFound
		}
		if err := write(tx); err != nil {
			return err
		}
		if err := validateStoredSignalProfiles(ctx, tx); err != nil {
			return err
		}
		return resolveStoredAnchors(ctx, tx)
	}))
}

func (s *Store) CreateSignal(ctx context.Context, value model.SignalDefinition) error {
	return s.writeSignal(ctx, value, true)
}
func (s *Store) UpdateSignal(ctx context.Context, value model.SignalDefinition) error {
	return s.writeSignal(ctx, value, false)
}
func (s *Store) writeSignal(ctx context.Context, value model.SignalDefinition, create bool) error {
	return s.writeSignalResource(ctx, "signals", value.ID, create, func(tx *sqlite.Tx) error {
		profiles, err := readSignalProfiles(ctx, tx)
		if err != nil {
			return err
		}
		value, profiles, err = instantiateSignalProfile(ctx, tx, value, profiles)
		if err != nil {
			return err
		}
		return upsertSignal(ctx, tx, value, profiles)
	})
}

// Public signal writes copy templates once. Legacy imports keep their original
// shared references until the signal is explicitly edited through this API.
func instantiateSignalProfile(ctx context.Context, tx *sqlite.Tx, value model.SignalDefinition, profiles []model.SignalProfile) (model.SignalDefinition, []model.SignalProfile, error) {
	var p model.SignalProfile
	for _, candidate := range profiles {
		if candidate.ID == value.ProfileID {
			p = candidate
			break
		}
	}
	if value.ProfileConfiguration != nil {
		configured := model.NormalizeSignalProfile(*value.ProfileConfiguration)
		if configured.ID != value.ProfileID {
			return value, profiles, fmt.Errorf("%w: profileConfiguration ID must match profileId", model.ErrInvalidSignal)
		}
		p = configured
	}
	if p.ID == "" {
		return value, profiles, fmt.Errorf("%w: missing signal profile", ErrNotFound)
	}
	if p.OwnerSignalID != "" && p.OwnerSignalID != value.ID {
		return value, profiles, fmt.Errorf("%w: another signal owns this profile", ErrConflict)
	}
	source := p.SourceProfileID
	if p.OwnerSignalID == "" {
		for _, original := range profiles {
			if original.ID == p.ID {
				if original.OwnerSignalID == value.ID {
					source = original.SourceProfileID
				} else {
					source = original.ID
				}
				break
			}
		}
	}
	p = model.NormalizeSignalProfile(p)
	p.ID, p.OwnerSignalID, p.SourceProfileID = model.SignalInstanceProfileID(value.ID), value.ID, source
	if err := upsertSignalProfile(ctx, tx, p); err != nil {
		return value, profiles, err
	}
	value.ProfileID, value.ProfileConfiguration = p.ID, nil
	profiles, err := readSignalProfiles(ctx, tx)
	return value, profiles, err
}
func (s *Store) CreateSignalProfile(ctx context.Context, p model.SignalProfile) error {
	return s.writeSignalProfile(ctx, p, true)
}
func (s *Store) UpdateSignalProfile(ctx context.Context, p model.SignalProfile) error {
	return s.writeSignalProfile(ctx, p, false)
}
func (s *Store) writeSignalProfile(ctx context.Context, p model.SignalProfile, create bool) error {
	return s.writeSignalResource(ctx, "signal_profiles", p.ID, create, func(tx *sqlite.Tx) error { return upsertSignalProfile(ctx, tx, p) })
}
func (s *Store) CreateSignalDecoderProfile(ctx context.Context, p model.SignalDecoderProfile) error {
	return s.writeDecoderProfile(ctx, p, true)
}
func (s *Store) UpdateSignalDecoderProfile(ctx context.Context, p model.SignalDecoderProfile) error {
	return s.writeDecoderProfile(ctx, p, false)
}
func (s *Store) writeDecoderProfile(ctx context.Context, p model.SignalDecoderProfile, create bool) error {
	return s.writeSignalResource(ctx, "signal_decoder_profiles", p.ID, create, func(tx *sqlite.Tx) error { return upsertSignalDecoderProfile(ctx, tx, p) })
}

func (s *Store) SignalDecoderProfile(ctx context.Context, id string) (model.SignalDecoderProfile, error) {
	items, err := s.ListSignalDecoderProfiles(ctx)
	if err != nil {
		return model.SignalDecoderProfile{}, err
	}
	for _, p := range items {
		if p.ID == id {
			return p, nil
		}
	}
	return model.SignalDecoderProfile{}, ErrNotFound
}
