package store

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/sqlite"
)

func readSignalDecoderProfiles(ctx context.Context, reader signalReader) ([]model.SignalDecoderProfile, error) {
	rows, err := reader.QueryContext(ctx, `SELECT definition_json FROM signal_decoder_profiles ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []model.SignalDecoderProfile{}
	for rows.Next() {
		var data []byte
		var p model.SignalDecoderProfile
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, &p); err != nil {
			return nil, err
		}
		if err := model.ValidateSignalDecoderProfile(p); err != nil {
			return nil, err
		}
		result = append(result, p)
	}
	return result, rows.Err()
}

func (s *Store) ListSignalDecoderProfiles(ctx context.Context) ([]model.SignalDecoderProfile, error) {
	return readSignalDecoderProfiles(ctx, s.DB)
}

func decoderProfileUsed(ctx context.Context, tx *sqlite.Tx, id string) (bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT 1 FROM signals WHERE json_extract(definition_json,'$.endpoint.decoderProfileId')=? LIMIT 1`, id)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	used := rows.Next()
	return used, rows.Err()
}

func upsertSignalDecoderProfile(ctx context.Context, tx *sqlite.Tx, p model.SignalDecoderProfile) error {
	if err := model.ValidateSignalDecoderProfile(p); err != nil {
		return err
	}
	current, err := readSignalDecoderProfiles(ctx, tx)
	if err != nil {
		return err
	}
	for _, old := range current {
		if old.ID == p.ID && (!maps.Equal(old.AspectCodes, p.AspectCodes) || !reflect.DeepEqual(old.Capabilities, p.Capabilities)) {
			used, err := decoderProfileUsed(ctx, tx, p.ID)
			if err != nil {
				return err
			}
			if used {
				return fmt.Errorf("%w: decoder profile %q is in use; clone it before changing codes or capabilities", ErrConflict, p.ID)
			}
		}
	}
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO signal_decoder_profiles(id,definition_json) VALUES(?,?) ON CONFLICT(id) DO UPDATE SET definition_json=excluded.definition_json`, p.ID, string(data))
	return err
}

func (s *Store) SetSignalDecoderProfile(ctx context.Context, p model.SignalDecoderProfile) error {
	return signalStoreError(s.DB.WithTransaction(ctx, func(tx *sqlite.Tx) error {
		if err := upsertSignalDecoderProfile(ctx, tx, p); err != nil {
			return err
		}
		return validateStoredSignalProfiles(ctx, tx)
	}))
}

func (s *Store) DeleteSignalDecoderProfile(ctx context.Context, id string) error {
	return s.DB.WithTransaction(ctx, func(tx *sqlite.Tx) error {
		used, err := decoderProfileUsed(ctx, tx, id)
		if err != nil {
			return err
		}
		if used {
			return fmt.Errorf("%w: decoder profile is in use", ErrConflict)
		}
		result, err := tx.ExecContext(ctx, `DELETE FROM signal_decoder_profiles WHERE id=?`, id)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// Check immutability before layout replacement can remove the old references.
// The final store transaction validates all retained/new bindings together.
func replaceSignalDecoderProfiles(ctx context.Context, tx *sqlite.Tx, profiles []model.SignalDecoderProfile, replace bool) error {
	seen := map[string]bool{}
	for _, p := range profiles {
		if seen[p.ID] {
			return ErrConflict
		}
		seen[p.ID] = true
		if err := upsertSignalDecoderProfile(ctx, tx, p); err != nil {
			return err
		}
	}
	if replace {
		current, err := readSignalDecoderProfiles(ctx, tx)
		if err != nil {
			return err
		}
		for _, p := range current {
			if !seen[p.ID] {
				if _, err := tx.ExecContext(ctx, `DELETE FROM signal_decoder_profiles WHERE id=?`, p.ID); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
