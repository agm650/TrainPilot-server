package store

import (
	"context"

	"github.com/agm650/TrainPilot-server/internal/domain"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/persistence/faults"
	"github.com/agm650/TrainPilot-server/internal/presentation"
	"github.com/agm650/TrainPilot-server/internal/sqlite"
	"github.com/agm650/TrainPilot-server/internal/topology"
)

var ErrPresentationRevisionConflict = faults.ErrPresentationRevisionConflict
var ErrSignalAnchorUpgradeRequired = domain.ErrSignalAnchorUpgradeRequired

func (s *Store) LayoutPresentationDefinition(ctx context.Context) (out model.LayoutPresentationDefinition, err error) {
	err = s.DB.WithTransaction(ctx, func(tx *sqlite.Tx) error { var e error; out, e = readPresentationDefinition(ctx, tx); return e })
	return
}

func readPresentationDefinition(ctx context.Context, tx *sqlite.Tx) (model.LayoutPresentationDefinition, error) {
	l, err := layoutPresentationResources(ctx, tx)
	if err != nil {
		return model.LayoutPresentationDefinition{}, err
	}
	p, err := readLayoutPresentation(ctx, tx)
	if err != nil {
		return model.LayoutPresentationDefinition{}, err
	}
	p, err = presentation.Resolve(p, l)
	if err != nil {
		return model.LayoutPresentationDefinition{}, err
	}
	d, err := presentation.Definition(p)
	if err != nil {
		return d, err
	}
	t, err := topology.DefinitionFromLayout(l)
	if err != nil {
		return d, err
	}
	d.TopologyRevision, d.SignallingRevision = t.Revision, t.SignallingRevision
	return d, nil
}

// Compare-and-swap and geometry resolution share the SQLite write transaction.
// The HTTP configuration lock also orders event publication with other edits.
func (s *Store) UpdateLayoutPresentation(ctx context.Context, p model.LayoutPresentation, etag string) (out model.LayoutPresentationDefinition, changed bool, err error) {
	err = s.DB.WithTransaction(ctx, func(tx *sqlite.Tx) error {
		old, e := readPresentationDefinition(ctx, tx)
		if e != nil {
			return e
		}
		if presentation.ETag(old) != etag {
			return ErrPresentationRevisionConflict
		}
		if e := replaceLayoutPresentation(ctx, tx, p); e != nil {
			return e
		}
		out, e = readPresentationDefinition(ctx, tx)
		if e != nil {
			return e
		}
		changed = out.Revision != old.Revision
		return nil
	})
	return
}

func completePresentationResources(ctx context.Context, tx *sqlite.Tx, l model.LayoutDefinition) (model.LayoutDefinition, error) {
	if err := loadTurnoutDefinitions(ctx, tx, l.Turnouts); err != nil {
		return l, err
	}
	var err error
	l.TurnoutTopologies, err = readTurnoutTopologies(ctx, tx)
	if err != nil {
		return l, err
	}
	l.Routes, err = readRouteDefinitions(ctx, tx)
	if err != nil {
		return l, err
	}
	indexes := map[string]int{}
	for i, b := range l.Blocks {
		indexes[b.ID] = i
	}
	for _, q := range []struct {
		sql      string
		turnouts bool
	}{
		{`SELECT block_id,track_section_id FROM block_track_sections`, false},
		{`SELECT block_id,turnout_id FROM block_turnouts`, true},
	} {
		rows, e := tx.QueryContext(ctx, q.sql)
		if e != nil {
			return l, e
		}
		for rows.Next() {
			var block, id string
			if e := rows.Scan(&block, &id); e != nil {
				rows.Close()
				return l, e
			}
			i := indexes[block]
			if q.turnouts {
				l.Blocks[i].TurnoutIDs = append(l.Blocks[i].TurnoutIDs, id)
			} else {
				l.Blocks[i].TrackSectionIDs = append(l.Blocks[i].TrackSectionIDs, id)
			}
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return l, e
		}
	}
	return l, nil
}

// Logical direction changes update stored graphic coordinates atomically.
func resolveStoredAnchors(ctx context.Context, tx *sqlite.Tx) error {
	p, err := readLayoutPresentation(ctx, tx)
	if err != nil {
		return err
	}
	has := false
	for _, v := range p.Signals {
		has = has || v.Anchor != nil
	}
	if !has {
		return nil
	}
	l, err := layoutPresentationResources(ctx, tx)
	if err != nil {
		return err
	}
	p, err = presentation.Resolve(p, l)
	if err != nil {
		return err
	}
	for _, v := range p.Signals {
		if v.Anchor != nil {
			if _, err := tx.ExecContext(ctx, `UPDATE layout_signal_positions SET x=?,y=?,rotation_degrees=? WHERE signal_id=?`, v.X, v.Y, v.RotationDegrees, v.SignalID); err != nil {
				return err
			}
		}
	}
	return nil
}
