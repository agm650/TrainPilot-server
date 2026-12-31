package store

import (
	"context"
	"github.com/agm650/TrainPilot-server/internal/model"
)

func (s *Store) ExportLayout(ctx context.Context) (model.LayoutDefinition, error) {
	blocks, err := s.ListBlockDefinitions(ctx)
	if err != nil {
		return model.LayoutDefinition{}, err
	}
	turnouts, err := s.ListTurnouts(ctx)
	if err != nil {
		return model.LayoutDefinition{}, err
	}
	mappings, err := s.ListFeedbackMappings(ctx)
	if err != nil {
		return model.LayoutDefinition{}, err
	}
	providers, err := s.ListOccupancyProviders(ctx)
	if err != nil {
		return model.LayoutDefinition{}, err
	}
	occupancyMappings, err := s.ListOccupancySensorMappings(ctx)
	if err != nil {
		return model.LayoutDefinition{}, err
	}
	topology, err := s.GetTopologyDefinition(ctx)
	if err != nil {
		return model.LayoutDefinition{}, err
	}
	presentation, err := s.GetLayoutPresentation(ctx)
	if err != nil {
		return model.LayoutDefinition{}, err
	}
	routes, err := s.ListRoutes(ctx)
	if err != nil {
		return model.LayoutDefinition{}, err
	}
	defs := make([]model.RouteDefinition, 0, len(routes))
	for _, route := range routes {
		def := model.RouteDefinition{ID: route.ID, Name: route.Name, TurnoutStates: map[string]string{}}
		if err := s.DB.QueryRowContext(ctx, `SELECT entry_node_id,exit_node_id FROM routes WHERE id=?`, route.ID).Scan(&def.EntryNodeID, &def.ExitNodeID); err != nil {
			return model.LayoutDefinition{}, err
		}
		rows, err := s.DB.QueryContext(ctx, `SELECT block_id FROM route_blocks WHERE route_id=? ORDER BY block_id`, route.ID)
		if err != nil {
			return model.LayoutDefinition{}, err
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return model.LayoutDefinition{}, err
			}
			def.BlockIDs = append(def.BlockIDs, id)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return model.LayoutDefinition{}, err
		}
		rows.Close()
		def.TurnoutStates, err = s.RouteTurnoutRequirements(ctx, route.ID)
		if err != nil {
			return model.LayoutDefinition{}, err
		}
		rows, err = s.DB.QueryContext(ctx, `SELECT conflict_route_id FROM route_conflicts WHERE route_id=? ORDER BY conflict_route_id`, route.ID)
		if err != nil {
			return model.LayoutDefinition{}, err
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return model.LayoutDefinition{}, err
			}
			def.ConflictRouteIDs = append(def.ConflictRouteIDs, id)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return model.LayoutDefinition{}, err
		}
		rows.Close()
		defs = append(defs, def)
	}
	return model.LayoutDefinition{
		SignalProfiles: topology.SignalProfiles, Signals: topology.Signals, SignalDecoderProfiles: topology.SignalDecoderProfiles,
		Presentation:            &presentation,
		Blocks:                  blocks,
		Turnouts:                turnouts,
		Routes:                  defs,
		FeedbackMappings:        mappings,
		OccupancyProviders:      providers,
		OccupancySensorMappings: occupancyMappings,
		TopologyNodes:           topology.TopologyNodes,
		TrackSections:           topology.TrackSections,
		TurnoutTopologies:       topology.TurnoutTopologies,
	}, nil
}
