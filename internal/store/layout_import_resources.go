package store

import (
	"context"
	"fmt"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/sqlite"
)

func rejectOmittedBlockResourceChanges(ctx context.Context, tx *sqlite.Tx, layout model.LayoutDefinition, replace bool) error {
	if replace {
		return nil
	}
	includedBlocks := make(map[string]bool, len(layout.Blocks))
	for _, block := range layout.Blocks {
		includedBlocks[block.ID] = true
	}
	for _, section := range layout.TrackSections {
		owner, exists, err := blockOwnerForResource(ctx, tx, `SELECT block_id FROM block_track_sections WHERE track_section_id=?`, section.ID)
		if err != nil {
			return err
		}
		if exists && !includedBlocks[owner] {
			return fmt.Errorf("%w: track section %q belongs to omitted block %q", ErrConflict, section.ID, owner)
		}
	}
	for _, turnout := range layout.TurnoutTopologies {
		owner, exists, err := blockOwnerForResource(ctx, tx, `SELECT block_id FROM block_turnouts WHERE turnout_id=?`, turnout.TurnoutID)
		if err != nil {
			return err
		}
		if exists && !includedBlocks[owner] {
			return fmt.Errorf("%w: turnout %q belongs to omitted block %q", ErrConflict, turnout.TurnoutID, owner)
		}
	}
	return nil
}

func blockOwnerForResource(ctx context.Context, tx *sqlite.Tx, query, resourceID string) (string, bool, error) {
	rows, err := tx.QueryContext(ctx, query, resourceID)
	if err != nil {
		return "", false, err
	}
	defer rows.Close()
	if !rows.Next() {
		return "", false, rows.Err()
	}
	var owner string
	if err := rows.Scan(&owner); err != nil {
		return "", false, err
	}
	return owner, true, rows.Err()
}

func replaceBlockMemberships(ctx context.Context, tx *sqlite.Tx, blocks []model.BlockDefinition) error {
	for _, block := range blocks {
		for _, query := range []string{
			`DELETE FROM block_track_sections WHERE block_id=?`,
			`DELETE FROM block_turnouts WHERE block_id=?`,
		} {
			if _, err := tx.ExecContext(ctx, query, block.ID); err != nil {
				return err
			}
		}
	}
	for _, block := range blocks {
		for _, sectionID := range block.TrackSectionIDs {
			if _, err := tx.ExecContext(ctx, `INSERT INTO block_track_sections(block_id,track_section_id) VALUES(?,?)`, block.ID, sectionID); err != nil {
				return fmt.Errorf("store block %q track section %q: %w", block.ID, sectionID, err)
			}
		}
		for _, turnoutID := range block.TurnoutIDs {
			if _, err := tx.ExecContext(ctx, `INSERT INTO block_turnouts(block_id,turnout_id) VALUES(?,?)`, block.ID, turnoutID); err != nil {
				return fmt.Errorf("store block %q turnout %q: %w", block.ID, turnoutID, err)
			}
		}
	}
	return nil
}
