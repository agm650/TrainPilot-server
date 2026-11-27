package store

import (
	"context"
	"github.com/agm650/TrainPilot-server/internal/model"
)

// Read all references with the caller's transaction, including during signal
// CRUD validation. No out-of-transaction reads can mix route configurations.
func readRouteDefinitions(ctx context.Context, reader signalReader) ([]model.RouteDefinition, error) {
	rows, err := reader.QueryContext(ctx, `SELECT id,name,entry_node_id,exit_node_id FROM routes ORDER BY id`)
	if err != nil {
		return nil, err
	}
	result := []model.RouteDefinition{}
	index := map[string]int{}
	for rows.Next() {
		var d model.RouteDefinition
		if err := rows.Scan(&d.ID, &d.Name, &d.EntryNodeID, &d.ExitNodeID); err != nil {
			rows.Close()
			return nil, err
		}
		d.TurnoutStates = map[string]string{}
		index[d.ID] = len(result)
		result = append(result, d)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	for _, table := range []string{"route_blocks", "route_turnouts", "route_conflicts"} {
		query := `SELECT route_id,block_id,'' FROM route_blocks ORDER BY route_id,block_id`
		if table == "route_turnouts" {
			query = `SELECT route_id,turnout_id,required_state FROM route_turnouts ORDER BY route_id,turnout_id`
		}
		if table == "route_conflicts" {
			query = `SELECT route_id,conflict_route_id,'' FROM route_conflicts ORDER BY route_id,conflict_route_id`
		}
		rows, err := reader.QueryContext(ctx, query)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id, ref, state string
			if err := rows.Scan(&id, &ref, &state); err != nil {
				rows.Close()
				return nil, err
			}
			i := index[id]
			switch table {
			case "route_blocks":
				result[i].BlockIDs = append(result[i].BlockIDs, ref)
			case "route_turnouts":
				result[i].TurnoutStates[ref] = state
			case "route_conflicts":
				result[i].ConflictRouteIDs = append(result[i].ConflictRouteIDs, ref)
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}
