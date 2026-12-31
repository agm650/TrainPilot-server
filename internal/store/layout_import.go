package store

import (
	"context"
	"errors"
	"github.com/agm650/TrainPilot-server/internal/model"
	presentationpkg "github.com/agm650/TrainPilot-server/internal/presentation"
	"github.com/agm650/TrainPilot-server/internal/sqlite"
	"github.com/agm650/TrainPilot-server/internal/topology"
)

func (s *Store) ImportLayout(ctx context.Context, layout model.LayoutDefinition, replace bool) error {
	return s.importLayout(ctx, layout, replace, false)
}

var errLayoutDryRun = errors.New("layout dry run completed")

// ValidateLayoutImport executes the same statements as ImportLayout and rolls
// them back. This also checks constraints that depend on current store state.
func (s *Store) ValidateLayoutImport(ctx context.Context, layout model.LayoutDefinition, replace bool) error {
	err := s.importLayout(ctx, layout, replace, true)
	if err == errLayoutDryRun {
		return nil
	}
	return err
}

func (s *Store) importLayout(ctx context.Context, layout model.LayoutDefinition, replace, dryRun bool) error {
	return s.importLayoutVersion(ctx, layout, replace, dryRun, 0, nil)
}

func (s *Store) importLayoutVersion(ctx context.Context, layout model.LayoutDefinition, replace, dryRun bool, version int, plan *LayoutImportPlan) error {
	if !dryRun {
		unlockConfiguration := s.lockTurnoutConfigurationMutation()
		defer unlockConfiguration()
	}
	unlockRouting := s.lockSignalRoutingMutation()
	defer unlockRouting()
	normalizedTurnouts := make([]model.Turnout, len(layout.Turnouts))
	for index, turnout := range layout.Turnouts {
		normalized, err := model.NormalizeTurnout(turnout)
		if err != nil {
			return err
		}
		normalizedTurnouts[index] = normalized
	}
	validatedLayout := layout
	validatedLayout.Turnouts = normalizedTurnouts
	graph, err := topology.Build(validatedLayout)
	if err != nil {
		return err
	}
	if err := topology.RouteValidationErrors(topology.ValidateRouteDefinitions(graph, layout.Routes, normalizedTurnouts)); err != nil {
		return err
	}
	if err := validateTurnoutAddressOwnership(normalizedTurnouts); err != nil {
		return err
	}

	return s.DB.WithTransaction(ctx, func(tx *sqlite.Tx) error {
		if err := preserveTurnoutInitializations(ctx, tx, normalizedTurnouts); err != nil {
			return err
		}

		currentResources, err := layoutPresentationResources(ctx, tx)
		if err != nil {
			return err
		}
		currentPresentation, err := readLayoutPresentation(ctx, tx)
		if err != nil {
			return err
		}
		if err := guardLegacyAnchors(currentResources, currentPresentation, layout, replace, version); err != nil {
			return err
		}
		layout = cascadeSectionSignals(currentResources, layout, replace)
		validatedLayout = layout
		validatedLayout.Turnouts = normalizedTurnouts
		resources, err := effectivePresentationResources(currentResources, validatedLayout, replace)
		if err != nil {
			return err
		}
		presentation, err := effectiveLayoutPresentation(currentPresentation, layout.Presentation, replace)
		if err != nil {
			return err
		}
		presentation, err = presentationpkg.Resolve(presentation, resources)
		if err != nil {
			return err
		}
		if err := rejectPendingTurnoutConfiguration(ctx, tx, normalizedTurnouts, replace); err != nil {
			return err
		}
		if err := rejectOmittedBlockResourceChanges(ctx, tx, layout, replace); err != nil {
			return err
		}
		if !replace {
			if err := rejectExistingTurnoutAddressConflicts(ctx, tx, normalizedTurnouts); err != nil {
				return err
			}
		}
		if err := replaceSignalDecoderProfiles(ctx, tx, layout.SignalDecoderProfiles, replace); err != nil {
			return err
		}
		if replace {
			if err := replaceSignalDefinitions(ctx, tx, nil, nil, true); err != nil {
				return err
			}
			if err := clearTopologyDefinition(ctx, tx); err != nil {
				return err
			}
			for _, q := range []string{`DELETE FROM route_conflicts`, `DELETE FROM route_turnouts`, `DELETE FROM route_blocks`, `DELETE FROM routes`, `DELETE FROM occupancy_sensor_mappings`, `DELETE FROM turnouts`, `DELETE FROM blocks`} {
				if _, err := tx.ExecContext(ctx, q); err != nil {
					return err
				}
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM occupancy_providers`); err != nil {
				return err
			}
		}
		for _, provider := range layout.OccupancyProviders {
			if err := model.ValidateOccupancyProvider(provider); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO occupancy_providers(id,type,priority,required,stale_after_ns,freshness_required,track_power_dependent)
				VALUES(?,?,?,?,?,?,?)
				ON CONFLICT(id) DO UPDATE SET type=excluded.type,priority=excluded.priority,required=excluded.required,
					stale_after_ns=excluded.stale_after_ns,freshness_required=excluded.freshness_required,track_power_dependent=COALESCE(excluded.track_power_dependent,occupancy_providers.track_power_dependent)`,
				provider.ID, provider.Type, provider.Priority, boolInt(provider.Required), int64(provider.StaleAfter), boolInt(provider.FreshnessRequired), nullableBool(provider.TrackPowerDependent)); err != nil {
				return err
			}
		}
		for _, b := range layout.Blocks {
			if _, err := tx.ExecContext(ctx, `INSERT INTO blocks(id,name,occupied) VALUES(?,?,0) ON CONFLICT(id) DO UPDATE SET name=excluded.name`, b.ID, b.Name); err != nil {
				return err
			}
		}
		for _, turnout := range normalizedTurnouts {
			if err := upsertTurnout(ctx, tx, turnout); err != nil {
				return err
			}
		}
		if err := upsertTopologyDefinition(ctx, tx, layout); err != nil {
			return err
		}
		if err := replaceBlockMemberships(ctx, tx, layout.Blocks); err != nil {
			return err
		}

		for _, m := range layout.FeedbackMappings {
			providerType := "current-detection"
			if m.Provider == "simulator" {
				providerType = "simulator"
			}
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO occupancy_providers(id,type,priority,required,stale_after_ns,freshness_required) VALUES(?,?,100,1,0,0)`, m.Provider, providerType); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO occupancy_sensor_mappings(provider_id,sensor_id,block_id) VALUES(?,CAST(? AS TEXT),?) ON CONFLICT(provider_id,sensor_id) DO UPDATE SET block_id=excluded.block_id`, m.Provider, m.Address, m.BlockID); err != nil {
				return err
			}
		}
		for _, mapping := range layout.OccupancySensorMappings {
			if err := model.ValidateOccupancySensorMapping(mapping); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO occupancy_sensor_mappings(provider_id,sensor_id,block_id,required,priority)
				VALUES(?,?,?,?,?)
				ON CONFLICT(provider_id,sensor_id) DO UPDATE SET block_id=excluded.block_id,required=excluded.required,priority=excluded.priority`,
				mapping.ProviderID, mapping.SensorID, mapping.BlockID, nullableBool(mapping.Required), nullableInt(mapping.Priority)); err != nil {
				return err
			}
		}
		// First pass: create every route so conflict foreign keys can resolve.
		for _, r := range layout.Routes {
			if _, err := tx.ExecContext(ctx, `INSERT INTO routes(id,name,state,reserved_by_session,entry_node_id,exit_node_id) VALUES(?,?,'idle','',?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,state='idle',reserved_by_session='',entry_node_id=excluded.entry_node_id,exit_node_id=excluded.exit_node_id`, r.ID, r.Name, r.EntryNodeID, r.ExitNodeID); err != nil {
				return err
			}
		}
		// Second pass: replace route relationships.
		for _, r := range layout.Routes {
			for _, q := range []string{`DELETE FROM route_blocks WHERE route_id=?`, `DELETE FROM route_turnouts WHERE route_id=?`, `DELETE FROM route_conflicts WHERE route_id=?`} {
				if _, err := tx.ExecContext(ctx, q, r.ID); err != nil {
					return err
				}
			}
			for _, blockID := range r.BlockIDs {
				if _, err := tx.ExecContext(ctx, `INSERT INTO route_blocks(route_id,block_id) VALUES(?,?)`, r.ID, blockID); err != nil {
					return err
				}
			}
			for turnoutID, state := range r.TurnoutStates {
				if _, err := tx.ExecContext(ctx, `INSERT INTO route_turnouts(route_id,turnout_id,required_state) VALUES(?,?,?)`, r.ID, turnoutID, state); err != nil {
					return err
				}
			}
			for _, conflictID := range r.ConflictRouteIDs {
				if _, err := tx.ExecContext(ctx, `INSERT INTO route_conflicts(route_id,conflict_route_id) VALUES(?,?)`, r.ID, conflictID); err != nil {
					return err
				}
			}
		}
		if err := replaceSignalDefinitions(ctx, tx, layout.SignalProfiles, layout.Signals, false); err != nil {
			return err
		}
		if err := replaceLayoutPresentation(ctx, tx, presentation); err != nil {
			return err
		}
		if plan != nil {
			next, err := readSignals(ctx, tx)
			if err != nil {
				return err
			}
			*plan = layoutRetirements(currentResources.Signals, next)
		}
		if dryRun {
			return errLayoutDryRun
		}
		return nil
	})
}
