package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/presentation"
	"github.com/agm650/TrainPilot-server/internal/sqlite"
)

// GetLayoutPresentation returns a stable, empty definition for older layouts.
func (s *Store) GetLayoutPresentation(ctx context.Context) (model.LayoutPresentation, error) {
	return readLayoutPresentation(ctx, s.DB)
}

type presentationReader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func readLayoutPresentation(ctx context.Context, reader presentationReader) (model.LayoutPresentation, error) {
	p := model.EmptyLayoutPresentation()
	rows, err := reader.QueryContext(ctx, `SELECT coordinate_system,grid_spacing FROM layout_presentation WHERE id=1`)
	if err != nil {
		return model.LayoutPresentation{}, fmt.Errorf("read layout presentation: %w", err)
	}
	if rows.Next() {
		if err := rows.Scan(&p.CoordinateSystem, &p.GridSpacing); err != nil {
			rows.Close()
			return model.LayoutPresentation{}, err
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return model.LayoutPresentation{}, err
	}
	rows.Close()

	rows, err = reader.QueryContext(ctx, `SELECT node_id,x,y FROM layout_node_positions ORDER BY node_id`)
	if err != nil {
		return model.LayoutPresentation{}, err
	}
	for rows.Next() {
		var node model.LayoutNodePosition
		if err := rows.Scan(&node.NodeID, &node.X, &node.Y); err != nil {
			rows.Close()
			return model.LayoutPresentation{}, err
		}
		p.Nodes = append(p.Nodes, node)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return model.LayoutPresentation{}, err
	}
	rows.Close()

	rows, err = reader.QueryContext(ctx, `SELECT track_section_id,segments_json FROM layout_track_paths ORDER BY track_section_id`)
	if err != nil {
		return model.LayoutPresentation{}, err
	}
	for rows.Next() {
		var path model.LayoutTrackPath
		var encoded string
		if err := rows.Scan(&path.TrackSectionID, &encoded); err != nil {
			rows.Close()
			return model.LayoutPresentation{}, err
		}
		if err := json.Unmarshal([]byte(encoded), &path.Segments); err != nil {
			rows.Close()
			return model.LayoutPresentation{}, fmt.Errorf("decode track path %q: %w", path.TrackSectionID, err)
		}
		p.TrackSections = append(p.TrackSections, path)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return model.LayoutPresentation{}, err
	}
	rows.Close()

	rows, err = reader.QueryContext(ctx, `SELECT turnout_id,x,y,rotation_degrees,mirrored FROM layout_turnout_positions ORDER BY turnout_id`)
	if err != nil {
		return model.LayoutPresentation{}, err
	}
	for rows.Next() {
		var turnout model.LayoutTurnoutPosition
		var mirrored int
		if err := rows.Scan(&turnout.TurnoutID, &turnout.X, &turnout.Y, &turnout.RotationDegrees, &mirrored); err != nil {
			rows.Close()
			return model.LayoutPresentation{}, err
		}
		turnout.Mirrored = mirrored != 0
		p.Turnouts = append(p.Turnouts, turnout)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return model.LayoutPresentation{}, err
	}
	rows.Close()

	rows, err = reader.QueryContext(ctx, `SELECT block_id,color,opacity FROM layout_block_styles ORDER BY block_id`)
	if err != nil {
		return model.LayoutPresentation{}, err
	}
	for rows.Next() {
		var block model.LayoutBlockStyle
		if err := rows.Scan(&block.BlockID, &block.Color, &block.Opacity); err != nil {
			rows.Close()
			return model.LayoutPresentation{}, err
		}
		p.Blocks = append(p.Blocks, block)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return model.LayoutPresentation{}, err
	}
	rows.Close()
	rows, err = reader.QueryContext(ctx, `SELECT p.signal_id,p.x,p.y,p.rotation_degrees,p.mirrored,COALESCE(a.anchor_json,'') FROM layout_signal_positions p LEFT JOIN layout_signal_anchors a ON a.signal_id=p.signal_id ORDER BY p.signal_id`)
	if err != nil {
		return model.LayoutPresentation{}, err
	}
	for rows.Next() {
		var value model.LayoutSignalPosition
		var mirrored int
		var anchor string
		if err := rows.Scan(&value.SignalID, &value.X, &value.Y, &value.RotationDegrees, &mirrored, &anchor); err != nil {
			rows.Close()
			return model.LayoutPresentation{}, err
		}
		value.Mirrored = mirrored != 0
		if anchor != "" {
			if err := json.Unmarshal([]byte(anchor), &value.Anchor); err != nil {
				rows.Close()
				return model.LayoutPresentation{}, err
			}
		}
		p.Signals = append(p.Signals, value)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return model.LayoutPresentation{}, err
	}
	return p, nil
}

// ReplaceLayoutPresentation replaces the drawing without changing topology or
// runtime state. Validation and replacement share one transaction.
func (s *Store) ReplaceLayoutPresentation(ctx context.Context, p model.LayoutPresentation) error {
	return s.DB.WithTransaction(ctx, func(tx *sqlite.Tx) error {
		return replaceLayoutPresentation(ctx, tx, p)
	})
}

func replaceLayoutPresentation(ctx context.Context, tx *sqlite.Tx, p model.LayoutPresentation) error {
	resources, err := layoutPresentationResources(ctx, tx)
	if err != nil {
		return err
	}
	p, err = presentation.Resolve(p, resources)
	if err != nil {
		return err
	}
	for _, table := range []string{"layout_signal_positions", "layout_track_paths", "layout_node_positions", "layout_turnout_positions", "layout_block_styles"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table); err != nil {
			return fmt.Errorf("clear %s: %w", table, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO layout_presentation(id,coordinate_system,grid_spacing) VALUES(1,?,?) ON CONFLICT(id) DO UPDATE SET coordinate_system=excluded.coordinate_system,grid_spacing=excluded.grid_spacing`, p.CoordinateSystem, p.GridSpacing); err != nil {
		return fmt.Errorf("store layout presentation metadata: %w", err)
	}
	for _, node := range p.Nodes {
		if _, err := tx.ExecContext(ctx, `INSERT INTO layout_node_positions(node_id,x,y) VALUES(?,?,?)`, node.NodeID, node.X, node.Y); err != nil {
			return fmt.Errorf("store node position %q: %w", node.NodeID, err)
		}
	}
	for _, path := range p.TrackSections {
		encoded, err := json.Marshal(path.Segments)
		if err != nil {
			return fmt.Errorf("encode track path %q: %w", path.TrackSectionID, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO layout_track_paths(track_section_id,segments_json) VALUES(?,?)`, path.TrackSectionID, string(encoded)); err != nil {
			return fmt.Errorf("store track path %q: %w", path.TrackSectionID, err)
		}
	}
	for _, turnout := range p.Turnouts {
		if _, err := tx.ExecContext(ctx, `INSERT INTO layout_turnout_positions(turnout_id,x,y,rotation_degrees,mirrored) VALUES(?,?,?,?,?)`, turnout.TurnoutID, turnout.X, turnout.Y, turnout.RotationDegrees, boolInt(turnout.Mirrored)); err != nil {
			return fmt.Errorf("store turnout position %q: %w", turnout.TurnoutID, err)
		}
	}
	for _, block := range p.Blocks {
		if _, err := tx.ExecContext(ctx, `INSERT INTO layout_block_styles(block_id,color,opacity) VALUES(?,?,?)`, block.BlockID, block.Color, block.Opacity); err != nil {
			return fmt.Errorf("store block style %q: %w", block.BlockID, err)
		}
	}
	for _, value := range p.Signals {
		if _, err := tx.ExecContext(ctx, `INSERT INTO layout_signal_positions(signal_id,x,y,rotation_degrees,mirrored) VALUES(?,?,?,?,?)`, value.SignalID, value.X, value.Y, value.RotationDegrees, boolInt(value.Mirrored)); err != nil {
			return err
		}
		if value.Anchor != nil {
			data, err := json.Marshal(value.Anchor)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO layout_signal_anchors(signal_id,anchor_json) VALUES(?,?)`, value.SignalID, string(data)); err != nil {
				return err
			}
		}
	}
	return nil
}

func layoutPresentationResources(ctx context.Context, tx *sqlite.Tx) (model.LayoutDefinition, error) {
	var layout model.LayoutDefinition
	rows, err := tx.QueryContext(ctx, `SELECT id,name,kind FROM topology_nodes`)
	if err != nil {
		return layout, err
	}
	for rows.Next() {
		var node model.TopologyNode
		if err := rows.Scan(&node.ID, &node.Name, &node.Kind); err != nil {
			rows.Close()
			return layout, err
		}
		layout.TopologyNodes = append(layout.TopologyNodes, node)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return layout, err
	}
	rows.Close()

	rows, err = tx.QueryContext(ctx, `SELECT id,name,node_a_id,node_b_id,length_mm FROM track_sections`)
	if err != nil {
		return layout, err
	}
	for rows.Next() {
		var section model.TrackSection
		if err := rows.Scan(&section.ID, &section.Name, &section.NodeAID, &section.NodeBID, &section.LengthMM); err != nil {
			rows.Close()
			return layout, err
		}
		layout.TrackSections = append(layout.TrackSections, section)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return layout, err
	}
	rows.Close()

	rows, err = tx.QueryContext(ctx, `SELECT id,name,kind FROM turnouts`)
	if err != nil {
		return layout, err
	}
	for rows.Next() {
		var turnout model.Turnout
		if err := rows.Scan(&turnout.ID, &turnout.Name, &turnout.Kind); err != nil {
			rows.Close()
			return layout, err
		}
		layout.Turnouts = append(layout.Turnouts, turnout)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return layout, err
	}
	rows.Close()

	rows, err = tx.QueryContext(ctx, `SELECT id,name FROM blocks`)
	if err != nil {
		return layout, err
	}
	for rows.Next() {
		var block model.BlockDefinition
		if err := rows.Scan(&block.ID, &block.Name); err != nil {
			rows.Close()
			return layout, err
		}
		layout.Blocks = append(layout.Blocks, block)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return layout, err
	}
	rows.Close()
	layout.Signals, err = readSignals(ctx, tx)
	if err != nil {
		return layout, err
	}
	layout.SignalProfiles, err = readSignalProfiles(ctx, tx)
	if err != nil {
		return layout, err
	}
	layout.SignalDecoderProfiles, err = readSignalDecoderProfiles(ctx, tx)
	if err != nil {
		return layout, err
	}
	return completePresentationResources(ctx, tx, layout)
}

func effectivePresentationResources(current, incoming model.LayoutDefinition, replace bool) (model.LayoutDefinition, error) {
	if replace {
		return incoming, nil
	}
	var err error
	current.SignalProfiles, err = mergePresentationItems(current.SignalProfiles, incoming.SignalProfiles, "signal profile", func(p model.SignalProfile) string { return p.ID })
	if err != nil {
		return current, err
	}
	current.SignalDecoderProfiles, err = mergePresentationItems(current.SignalDecoderProfiles, incoming.SignalDecoderProfiles, "decoder profile", func(p model.SignalDecoderProfile) string { return p.ID })
	if err != nil {
		return current, err
	}
	current.Routes, err = mergePresentationItems(current.Routes, incoming.Routes, "route", func(r model.RouteDefinition) string { return r.ID })
	if err != nil {
		return current, err
	}
	current.TurnoutTopologies, err = mergePresentationItems(current.TurnoutTopologies, incoming.TurnoutTopologies, "turnout topology", func(t model.TurnoutTopology) string { return t.TurnoutID })
	if err != nil {
		return current, err
	}
	current.Signals, err = mergePresentationItems(current.Signals, incoming.Signals, "signal", func(v model.SignalDefinition) string { return v.ID })
	if err != nil {
		return model.LayoutDefinition{}, err
	}
	current.TopologyNodes, err = mergePresentationItems(current.TopologyNodes, incoming.TopologyNodes, "node", func(item model.TopologyNode) string { return item.ID })
	if err != nil {
		return model.LayoutDefinition{}, err
	}
	current.TrackSections, err = mergePresentationItems(current.TrackSections, incoming.TrackSections, "track section", func(item model.TrackSection) string { return item.ID })
	if err != nil {
		return model.LayoutDefinition{}, err
	}
	current.Turnouts, err = mergePresentationItems(current.Turnouts, incoming.Turnouts, "turnout", func(item model.Turnout) string { return item.ID })
	if err != nil {
		return model.LayoutDefinition{}, err
	}
	current.Blocks, err = mergePresentationItems(current.Blocks, incoming.Blocks, "block", func(item model.BlockDefinition) string { return item.ID })
	return current, err
}

func effectiveLayoutPresentation(current model.LayoutPresentation, incoming *model.LayoutPresentation, replace bool) (model.LayoutPresentation, error) {
	if replace {
		if incoming == nil {
			return model.EmptyLayoutPresentation(), nil
		}
		return model.NormalizeLayoutPresentation(*incoming), nil
	}
	if incoming == nil {
		return current, nil
	}
	if incoming.CoordinateSystem != "" {
		current.CoordinateSystem = incoming.CoordinateSystem
	}
	if incoming.GridSpacing != 0 {
		current.GridSpacing = incoming.GridSpacing
	}
	var err error
	current.Signals, err = mergePresentationItems(current.Signals, incoming.Signals, "signal symbol", func(v model.LayoutSignalPosition) string { return v.SignalID })
	if err != nil {
		return model.LayoutPresentation{}, err
	}
	current.Nodes, err = mergePresentationItems(current.Nodes, incoming.Nodes, "node", func(item model.LayoutNodePosition) string { return item.NodeID })
	if err != nil {
		return model.LayoutPresentation{}, err
	}
	current.TrackSections, err = mergePresentationItems(current.TrackSections, incoming.TrackSections, "track section", func(item model.LayoutTrackPath) string { return item.TrackSectionID })
	if err != nil {
		return model.LayoutPresentation{}, err
	}
	current.Turnouts, err = mergePresentationItems(current.Turnouts, incoming.Turnouts, "turnout", func(item model.LayoutTurnoutPosition) string { return item.TurnoutID })
	if err != nil {
		return model.LayoutPresentation{}, err
	}
	current.Blocks, err = mergePresentationItems(current.Blocks, incoming.Blocks, "block", func(item model.LayoutBlockStyle) string { return item.BlockID })
	return current, err
}

func mergePresentationItems[T any](current, incoming []T, kind string, id func(T) string) ([]T, error) {
	merged := append([]T{}, current...)
	index := make(map[string]int, len(merged))
	for i, item := range merged {
		index[id(item)] = i
	}
	seen := make(map[string]bool, len(incoming))
	for _, item := range incoming {
		key := id(item)
		if seen[key] {
			return nil, fmt.Errorf("%w: duplicate %s %q", model.ErrInvalidLayoutPresentation, kind, key)
		}
		seen[key] = true
		if i, exists := index[key]; exists {
			merged[i] = item
		} else {
			index[key] = len(merged)
			merged = append(merged, item)
		}
	}
	return merged, nil
}
