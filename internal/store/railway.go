package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/sqlite"
	"github.com/agm650/TrainPilot-server/internal/station"
)

func (s *Store) ListLocomotives(ctx context.Context) (out []model.Locomotive, err error) {
	started := time.Now()
	out = make([]model.Locomotive, 0)
	defer func() { s.observe(ctx, "list_locomotives", started, err) }()
	rows, err := s.DB.QueryContext(ctx, `SELECT id,name,dcc_address,address_kind,speed_steps,manufacturer,model,functions_json FROM locomotives ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		x, err := scanLocomotive(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	err = rows.Err()
	return out, err
}
func (s *Store) GetLocomotive(ctx context.Context, id string) (x model.Locomotive, err error) {
	started := time.Now()
	defer func() { s.observe(ctx, "get_locomotive", started, err) }()
	x, err = scanLocomotive(s.DB.QueryRowContext(ctx, `SELECT id,name,dcc_address,address_kind,speed_steps,manufacturer,model,functions_json FROM locomotives WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return x, err
}
func (s *Store) CreateLocomotive(ctx context.Context, x model.Locomotive) error {
	functions, err := locomotiveFunctionsJSON(x.Functions)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO locomotives(id,name,dcc_address,address_kind,speed_steps,manufacturer,model,functions_json) VALUES(?,?,?,?,?,?,?,COALESCE(?,'[]'))`,
		x.ID, x.Name, x.DCCAddress, x.AddressKind, x.SpeedSteps, x.Manufacturer, x.Model, functions)
	if isUnique(err) {
		return ErrConflict
	}
	return err
}

func (s *Store) UpdateLocomotive(ctx context.Context, x model.Locomotive) error {
	functions, err := locomotiveFunctionsJSON(x.Functions)
	if err != nil {
		return err
	}
	return s.DB.WithTransaction(ctx, func(tx *sqlite.Tx) error {
		if err := ensureLocomotiveEditable(ctx, tx, x.ID); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `UPDATE locomotives SET name=?,dcc_address=?,address_kind=?,speed_steps=?,manufacturer=?,model=?,functions_json=COALESCE(?,functions_json) WHERE id=?`,
			x.Name, x.DCCAddress, x.AddressKind, x.SpeedSteps, x.Manufacturer, x.Model, functions, x.ID)
		if err != nil {
			return err
		}
		return requireAffected(res)
	})
}

func ensureLocomotiveEditable(ctx context.Context, tx *sqlite.Tx, id string) error {
	busy, err := hasRows(ctx, tx, `SELECT 1 FROM control_leases WHERE locomotive_id=? AND state IN ('active','stopping') LIMIT 1`, id)
	if err != nil {
		return err
	}
	if busy {
		return ErrConflict
	}
	return nil
}

func scanLocomotive(scanner interface{ Scan(...any) error }) (x model.Locomotive, err error) {
	var functions string
	if err = scanner.Scan(&x.ID, &x.Name, &x.DCCAddress, &x.AddressKind, &x.SpeedSteps, &x.Manufacturer, &x.Model, &functions); err != nil {
		return x, err
	}
	if err = json.Unmarshal([]byte(functions), &x.Functions); err != nil {
		return x, err
	}
	if x.Functions == nil {
		x.Functions = []model.LocomotiveFunction{}
	}
	return x, nil
}

func locomotiveFunctionsJSON(functions []model.LocomotiveFunction) (any, error) {
	if functions == nil {
		return nil, nil
	}
	if err := model.ValidateLocomotiveFunctions(functions); err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(functions)
	return string(encoded), err
}

func (s *Store) DeleteLocomotive(ctx context.Context, id string) error {
	// Keep control history intact. A locomotive that has ever been referenced by
	// a lease cannot be physically removed; callers may update it instead.
	return s.DB.WithTransaction(ctx, func(tx *sqlite.Tx) error {
		used, err := hasRows(ctx, tx, "SELECT 1 FROM control_leases WHERE locomotive_id=? LIMIT 1", id)
		if err != nil {
			return err
		}
		if used {
			return ErrConflict
		}
		res, err := tx.ExecContext(ctx, "DELETE FROM locomotives WHERE id=?", id)
		if err != nil {
			return err
		}
		return requireAffected(res)
	})
}
func (s *Store) ListBlocks(ctx context.Context) ([]model.Block, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,name,occupied FROM blocks ORDER BY name,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Block
	for rows.Next() {
		var x model.Block
		var occ int
		if err := rows.Scan(&x.ID, &x.Name, &occ); err != nil {
			return nil, err
		}
		x.Occupied = occ != 0
		out = append(out, x)
	}
	return out, rows.Err()
}
func (s *Store) SetBlockOccupied(ctx context.Context, id string, occupied bool) error {
	_, err := s.SetBlockOccupiedObserved(ctx, id, occupied)
	return err
}

func (s *Store) SetBlockOccupiedObserved(ctx context.Context, id string, occupied bool) (changed bool, err error) {
	started := time.Now()
	defer func() { s.observe(ctx, "update_block", started, err) }()
	value := boolInt(occupied)
	res, err := s.DB.ExecContext(ctx, `UPDATE blocks SET occupied=? WHERE id=? AND occupied<>?`, value, id, value)
	if err != nil {
		return false, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if affected > 0 {
		return true, nil
	}
	var exists int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM blocks WHERE id=?`, id).Scan(&exists); err != nil {
		return false, err
	}
	if exists == 0 {
		return false, ErrNotFound
	}
	return false, nil
}
func (s *Store) ListTurnouts(ctx context.Context) (out []model.Turnout, err error) {
	started := time.Now()
	defer func() { s.observe(ctx, "list_turnouts", started, err) }()
	rows, err := s.DB.QueryContext(ctx, `SELECT id,name,kind,desired_position,reported_position,pending,reported_status,quality,command_status,dcc_address,desired_state,reported_state FROM turnouts ORDER BY name,id`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var x model.Turnout
		var pending int
		if err := rows.Scan(&x.ID, &x.Name, &x.Kind, &x.DesiredPosition, &x.ReportedPosition, &pending, &x.ReportedStatus, &x.Quality, &x.CommandStatus, &x.DCCAddress, &x.DesiredState, &x.ReportedState); err != nil {
			rows.Close()
			return nil, err
		}
		x.Pending = pending != 0
		out = append(out, x)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if len(out) == 0 {
		return out, nil
	}
	if err := s.loadTurnoutDefinitions(ctx, out); err != nil {
		return nil, err
	}
	for i := range out {
		normalized, err := model.NormalizeTurnout(out[i])
		if err != nil {
			return nil, fmt.Errorf("load turnout %q: %w", out[i].ID, err)
		}
		out[i] = normalized
	}
	return out, nil
}

// loadTurnoutDefinitions loads each definition table once for the full list.
// GetTurnout keeps its focused lookup for commands and geometry validation.
func (s *Store) loadTurnoutDefinitions(ctx context.Context, turnouts []model.Turnout) error {
	return loadTurnoutDefinitions(ctx, s.DB, turnouts)
}

func loadTurnoutDefinitions(ctx context.Context, reader signalReader, turnouts []model.Turnout) error {
	index := make(map[string]int, len(turnouts))
	for i := range turnouts {
		index[turnouts[i].ID] = i
	}

	rows, err := reader.QueryContext(ctx, `SELECT turnout_id,endpoint_id,linear_address,inverted FROM turnout_endpoints ORDER BY turnout_id,ordinal,endpoint_id`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var turnoutID string
		var endpoint model.AccessoryEndpoint
		var inverted int
		if err := rows.Scan(&turnoutID, &endpoint.ID, &endpoint.LinearAddress, &inverted); err != nil {
			rows.Close()
			return err
		}
		if i, ok := index[turnoutID]; ok {
			endpoint.Inverted = inverted != 0
			turnouts[i].Endpoints = append(turnouts[i].Endpoints, endpoint)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	positions := make(map[string]map[string]int, len(turnouts))
	rows, err = reader.QueryContext(ctx, `SELECT turnout_id,position_id,label FROM turnout_positions ORDER BY turnout_id,ordinal,position_id`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var turnoutID, positionID, label string
		if err := rows.Scan(&turnoutID, &positionID, &label); err != nil {
			rows.Close()
			return err
		}
		if i, ok := index[turnoutID]; ok {
			if positions[turnoutID] == nil {
				positions[turnoutID] = make(map[string]int)
			}
			positions[turnoutID][positionID] = len(turnouts[i].Positions)
			turnouts[i].Positions = append(turnouts[i].Positions, model.TurnoutPositionDefinition{
				ID: positionID, Label: label, Endpoints: make(map[string]model.AccessoryPosition),
			})
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	rows, err = reader.QueryContext(ctx, `SELECT turnout_id,position_id,endpoint_id,required_position FROM turnout_position_endpoints ORDER BY turnout_id,position_id,endpoint_id`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var turnoutID, positionID, endpointID string
		var required model.AccessoryPosition
		if err := rows.Scan(&turnoutID, &positionID, &endpointID, &required); err != nil {
			rows.Close()
			return err
		}
		if i, ok := index[turnoutID]; ok {
			if position, ok := positions[turnoutID][positionID]; ok {
				turnouts[i].Positions[position].Endpoints[endpointID] = required
			}
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for i := range turnouts {
		steps, err := readTurnoutInitialization(ctx, reader, turnouts[i].ID)
		if err != nil {
			return err
		}
		turnouts[i].InitializationSequence = steps
	}
	return nil
}

func (s *Store) GetTurnout(ctx context.Context, id string) (x model.Turnout, err error) {
	started := time.Now()
	defer func() { s.observe(ctx, "get_turnout", started, err) }()
	return readCommandTurnout(ctx, s.DB, id)
}

func readCommandTurnout(ctx context.Context, reader signalReader, id string) (x model.Turnout, err error) {
	var pending int
	rows, err := reader.QueryContext(ctx, `SELECT id,name,kind,desired_position,reported_position,pending,reported_status,quality,command_status,dcc_address,desired_state,reported_state FROM turnouts WHERE id=?`, id)
	if err != nil {
		return x, err
	}
	if !rows.Next() {
		err := rows.Err()
		rows.Close()
		if err == nil {
			err = ErrNotFound
		}
		return x, err
	}
	err = rows.Scan(&x.ID, &x.Name, &x.Kind, &x.DesiredPosition, &x.ReportedPosition, &pending, &x.ReportedStatus, &x.Quality, &x.CommandStatus, &x.DCCAddress, &x.DesiredState, &x.ReportedState)
	rows.Close()
	if err != nil {
		return x, err
	}
	x.Pending = pending != 0
	if err := loadTurnoutDefinition(ctx, reader, &x); err != nil {
		return model.Turnout{}, err
	}
	normalized, err := model.NormalizeTurnout(x)
	if err != nil {
		return model.Turnout{}, fmt.Errorf("load turnout %q: %w", x.ID, err)
	}
	return normalized, nil
}

// TurnoutRuntimeState contains the persisted fields needed to confirm a
// command and publish a state event, without reloading the static definition.
// Callers must load the full turnout when they need to validate its geometry.
type TurnoutRuntimeState struct {
	ID               string
	DesiredPosition  string
	ReportedPosition string
	Pending          bool
	ReportedStatus   station.AccessoryReportState
	Quality          station.AccessoryReportQuality
	CommandStatus    model.TurnoutCommandStatus
}

func (s *Store) GetTurnoutRuntimeState(ctx context.Context, id string) (state TurnoutRuntimeState, err error) {
	started := time.Now()
	defer func() { s.observe(ctx, "get_turnout_state", started, err) }()
	var pending int
	err = s.DB.QueryRowContext(ctx, `SELECT id,desired_position,reported_position,pending,reported_status,quality,command_status FROM turnouts WHERE id=?`, id).
		Scan(&state.ID, &state.DesiredPosition, &state.ReportedPosition, &pending, &state.ReportedStatus, &state.Quality, &state.CommandStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return state, ErrNotFound
	}
	if err != nil {
		return state, err
	}
	state.Pending = pending != 0
	// Match the runtime defaults applied by model.NormalizeTurnout. Migrations
	// populate these fields, but older databases may still contain empty values.
	if state.ReportedStatus == "" || (state.ReportedStatus == station.AccessoryReportUnknown && state.ReportedPosition != "") {
		if state.ReportedPosition == "" {
			state.ReportedStatus = station.AccessoryReportUnknown
		} else {
			state.ReportedStatus = station.AccessoryReportKnown
		}
	}
	if state.Quality == "" && state.ReportedPosition != "" {
		state.Quality = station.AccessoryReportAssumed
	}
	if state.CommandStatus == "" {
		switch {
		case state.Pending:
			state.CommandStatus = model.TurnoutCommandPending
		case state.DesiredPosition != "" && state.DesiredPosition == state.ReportedPosition:
			state.CommandStatus = model.TurnoutCommandSucceeded
		default:
			state.CommandStatus = model.TurnoutCommandIdle
		}
	}
	if !state.ReportedStatus.Valid() || (state.Quality != "" && !state.Quality.Valid()) || !state.CommandStatus.Valid() {
		return TurnoutRuntimeState{}, fmt.Errorf("%w: turnout %q has invalid runtime state", model.ErrInvalidTurnout, id)
	}
	return state, nil
}

func (s *Store) ListTurnoutsByAccessoryAddress(ctx context.Context, address int) ([]model.Turnout, error) {
	// Read the runtime state and complete definition from one database snapshot.
	// Accessory feedback must not use a cached definition: ImportLayout may
	// replace an idle turnout's endpoint mapping at any time.
	rows, err := s.DB.QueryContext(ctx, `SELECT
		t.id,t.name,t.kind,t.desired_position,t.reported_position,t.pending,t.reported_status,t.quality,t.command_status,
		t.dcc_address,t.desired_state,t.reported_state,
		e.endpoint_id,e.linear_address,e.inverted,
		p.position_id,p.label,
		v.endpoint_id,v.required_position
		FROM turnout_endpoints AS matched
		JOIN turnouts AS t ON t.id=matched.turnout_id
		JOIN turnout_endpoints AS e ON e.turnout_id=t.id
		LEFT JOIN turnout_positions AS p ON p.turnout_id=t.id
		LEFT JOIN turnout_position_endpoints AS v ON v.turnout_id=t.id AND v.position_id=p.position_id
		WHERE matched.linear_address=?
		ORDER BY t.id,e.ordinal,e.endpoint_id,p.ordinal,p.position_id,v.endpoint_id`, address)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	turnouts := make([]model.Turnout, 0)
	var current model.Turnout
	var haveCurrent bool
	var endpoints map[string]bool
	var positions map[string]int
	appendCurrent := func() error {
		if !haveCurrent {
			return nil
		}
		normalized, err := model.NormalizeTurnout(current)
		if err != nil {
			return fmt.Errorf("load turnout %q: %w", current.ID, err)
		}
		turnouts = append(turnouts, normalized)
		return nil
	}
	for rows.Next() {
		var turnout model.Turnout
		var pending, linearAddress, inverted int
		var endpointID string
		var positionID, positionLabel, vectorEndpointID, vectorPosition sql.NullString
		if err := rows.Scan(
			&turnout.ID, &turnout.Name, &turnout.Kind, &turnout.DesiredPosition, &turnout.ReportedPosition,
			&pending, &turnout.ReportedStatus, &turnout.Quality, &turnout.CommandStatus,
			&turnout.DCCAddress, &turnout.DesiredState, &turnout.ReportedState,
			&endpointID, &linearAddress, &inverted,
			&positionID, &positionLabel, &vectorEndpointID, &vectorPosition,
		); err != nil {
			return nil, err
		}
		if !haveCurrent || current.ID != turnout.ID {
			if err := appendCurrent(); err != nil {
				return nil, err
			}
			turnout.Pending = pending != 0
			current = turnout
			haveCurrent = true
			endpoints = make(map[string]bool)
			positions = make(map[string]int)
		}
		if !endpoints[endpointID] {
			current.Endpoints = append(current.Endpoints, model.AccessoryEndpoint{
				ID: endpointID, LinearAddress: linearAddress, Inverted: inverted != 0,
			})
			endpoints[endpointID] = true
		}
		if positionID.Valid {
			index, exists := positions[positionID.String]
			if !exists {
				index = len(current.Positions)
				current.Positions = append(current.Positions, model.TurnoutPositionDefinition{
					ID: positionID.String, Label: positionLabel.String,
					Endpoints: make(map[string]model.AccessoryPosition),
				})
				positions[positionID.String] = index
			}
			if vectorEndpointID.Valid && vectorPosition.Valid {
				current.Positions[index].Endpoints[vectorEndpointID.String] = model.AccessoryPosition(vectorPosition.String)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := appendCurrent(); err != nil {
		return nil, err
	}
	return turnouts, nil
}
func (s *Store) SetTurnoutState(ctx context.Context, id, position string) error {
	unlockRouting := s.lockSignalRoutingMutation()
	defer unlockRouting()
	legacy := position
	if legacy != "straight" && legacy != "diverging" {
		legacy = "unknown"
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE turnouts SET desired_position=?,reported_position=?,pending=0,reported_status='known',quality='assumed',command_status='succeeded',desired_state=?,reported_state=? WHERE id=?`, position, position, legacy, legacy, id)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

func (s *Store) SetTurnoutDesiredPosition(ctx context.Context, id, position string, pending bool) (err error) {
	unlockRouting := s.lockSignalRoutingMutation()
	defer unlockRouting()
	started := time.Now()
	defer func() { s.observe(ctx, "update_turnout", started, err) }()
	legacy := position
	if legacy != "straight" && legacy != "diverging" {
		legacy = "unknown"
	}
	status := model.TurnoutCommandIdle
	if pending {
		status = model.TurnoutCommandPending
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE turnouts SET desired_position=?,pending=?,command_status=?,desired_state=? WHERE id=?`, position, pending, status, legacy, id)
	if err != nil {
		return err
	}
	err = requireAffected(res)
	return err
}

func (s *Store) SetTurnoutReportedPosition(ctx context.Context, id, position string, pending bool) error {
	unlockRouting := s.lockSignalRoutingMutation()
	defer unlockRouting()
	legacy := position
	if legacy != "straight" && legacy != "diverging" {
		legacy = "unknown"
	}
	status := model.TurnoutCommandSucceeded
	if pending {
		status = model.TurnoutCommandPending
	}
	reportedStatus := station.AccessoryReportKnown
	if position == "" {
		reportedStatus = station.AccessoryReportUnknown
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE turnouts SET reported_position=?,pending=?,reported_status=?,command_status=?,reported_state=? WHERE id=?`, position, pending, reportedStatus, status, legacy, id)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

func (s *Store) SetTurnoutObservation(ctx context.Context, id, position string, reportedStatus station.AccessoryReportState, quality station.AccessoryReportQuality) (err error) {
	unlockRouting := s.lockSignalRoutingMutation()
	defer unlockRouting()
	started := time.Now()
	defer func() { s.observe(ctx, "update_turnout", started, err) }()
	legacy := position
	if legacy != "straight" && legacy != "diverging" {
		legacy = "unknown"
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE turnouts SET reported_position=?,reported_status=?,quality=?,reported_state=? WHERE id=?`, position, reportedStatus, quality, legacy, id)
	if err != nil {
		return err
	}
	err = requireAffected(res)
	return err
}

func (s *Store) SetTurnoutCommandResult(ctx context.Context, id string, pending bool, status model.TurnoutCommandStatus) error {
	unlockRouting := s.lockSignalRoutingMutation()
	defer unlockRouting()
	res, err := s.DB.ExecContext(ctx, `UPDATE turnouts SET pending=?,command_status=? WHERE id=?`, boolInt(pending), status, id)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

func loadTurnoutDefinition(ctx context.Context, reader signalReader, turnout *model.Turnout) error {
	endpointRows, err := reader.QueryContext(ctx, `SELECT endpoint_id,linear_address,inverted FROM turnout_endpoints WHERE turnout_id=? ORDER BY ordinal,endpoint_id`, turnout.ID)
	if err != nil {
		return err
	}
	for endpointRows.Next() {
		var endpoint model.AccessoryEndpoint
		var inverted int
		if err := endpointRows.Scan(&endpoint.ID, &endpoint.LinearAddress, &inverted); err != nil {
			endpointRows.Close()
			return err
		}
		endpoint.Inverted = inverted != 0
		turnout.Endpoints = append(turnout.Endpoints, endpoint)
	}
	if err := endpointRows.Err(); err != nil {
		endpointRows.Close()
		return err
	}
	endpointRows.Close()

	positionRows, err := reader.QueryContext(ctx, `SELECT position_id,label FROM turnout_positions WHERE turnout_id=? ORDER BY ordinal,position_id`, turnout.ID)
	if err != nil {
		return err
	}
	for positionRows.Next() {
		var position model.TurnoutPositionDefinition
		if err := positionRows.Scan(&position.ID, &position.Label); err != nil {
			positionRows.Close()
			return err
		}
		position.Endpoints = map[string]model.AccessoryPosition{}
		turnout.Positions = append(turnout.Positions, position)
	}
	if err := positionRows.Err(); err != nil {
		positionRows.Close()
		return err
	}
	positionRows.Close()
	for i := range turnout.Positions {
		vectorRows, err := reader.QueryContext(ctx, `SELECT endpoint_id,required_position FROM turnout_position_endpoints WHERE turnout_id=? AND position_id=? ORDER BY endpoint_id`, turnout.ID, turnout.Positions[i].ID)
		if err != nil {
			return err
		}
		for vectorRows.Next() {
			var endpointID string
			var position model.AccessoryPosition
			if err := vectorRows.Scan(&endpointID, &position); err != nil {
				vectorRows.Close()
				return err
			}
			turnout.Positions[i].Endpoints[endpointID] = position
		}
		if err := vectorRows.Err(); err != nil {
			vectorRows.Close()
			return err
		}
		vectorRows.Close()
	}
	steps, err := readTurnoutInitialization(ctx, reader, turnout.ID)
	if err != nil {
		return err
	}
	turnout.InitializationSequence = steps
	return nil
}

func (s *Store) SeedDemo(ctx context.Context) error {
	stmts := []struct {
		q    string
		args []any
	}{
		{`INSERT OR IGNORE INTO locomotives(id,name,dcc_address,address_kind,speed_steps,manufacturer,model) VALUES(?,?,?,?,?,?,?)`, []any{"loco-bb26001", "BB 26001", 2601, "long", 128, "Jouef", "BB 26000"}},
		{`INSERT OR IGNORE INTO locomotives(id,name,dcc_address,address_kind,speed_steps,manufacturer,model) VALUES(?,?,?,?,?,?,?)`, []any{"loco-cc72030", "CC 72030", 7203, "long", 128, "Roco", "CC 72000"}},
		{`INSERT OR IGNORE INTO blocks(id,name,occupied) VALUES(?,?,0)`, []any{"block-a", "Gare voie 1"}},
		{`INSERT OR IGNORE INTO blocks(id,name,occupied) VALUES(?,?,0)`, []any{"block-b", "Pleine voie"}},
		{`INSERT OR IGNORE INTO blocks(id,name,occupied) VALUES(?,?,0)`, []any{"block-c", "Gare voie 2"}},
		{`INSERT OR IGNORE INTO occupancy_providers(id,type,priority,required,stale_after_ns,freshness_required) VALUES('simulator','simulator',100,1,0,0)`, nil},
		{`INSERT OR IGNORE INTO occupancy_sensor_mappings(provider_id,sensor_id,block_id) VALUES(?,?,?)`, []any{"simulator", "1", "block-a"}},
		{`INSERT OR IGNORE INTO occupancy_sensor_mappings(provider_id,sensor_id,block_id) VALUES(?,?,?)`, []any{"simulator", "2", "block-b"}},
		{`INSERT OR IGNORE INTO occupancy_sensor_mappings(provider_id,sensor_id,block_id) VALUES(?,?,?)`, []any{"simulator", "3", "block-c"}},
		{`INSERT OR IGNORE INTO turnouts(id,name,dcc_address,desired_state,reported_state,kind,desired_position,reported_position,pending,reported_status,quality,command_status) VALUES(?,?,?,?,?,'simple','straight','straight',0,'known','assumed','succeeded')`, []any{"turnout-1", "Aiguille entrée", 1, "straight", "straight"}},
		{`INSERT OR IGNORE INTO turnout_endpoints(turnout_id,endpoint_id,linear_address,inverted,ordinal) SELECT 'turnout-1','main',1,0,0 WHERE NOT EXISTS(SELECT 1 FROM turnout_endpoints WHERE turnout_id='turnout-1')`, nil},
		{`INSERT OR IGNORE INTO turnout_positions(turnout_id,position_id,label,ordinal) SELECT 'turnout-1','straight','',0 WHERE EXISTS(SELECT 1 FROM turnouts t JOIN turnout_endpoints e ON e.turnout_id=t.id WHERE t.id='turnout-1' AND t.kind='simple' AND e.endpoint_id='main')`, nil},
		{`INSERT OR IGNORE INTO turnout_positions(turnout_id,position_id,label,ordinal) SELECT 'turnout-1','diverging','',1 WHERE EXISTS(SELECT 1 FROM turnouts t JOIN turnout_endpoints e ON e.turnout_id=t.id WHERE t.id='turnout-1' AND t.kind='simple' AND e.endpoint_id='main')`, nil},
		{`INSERT OR IGNORE INTO turnout_position_endpoints(turnout_id,position_id,endpoint_id,required_position) SELECT 'turnout-1','straight','main','position1' WHERE EXISTS(SELECT 1 FROM turnout_positions WHERE turnout_id='turnout-1' AND position_id='straight') AND EXISTS(SELECT 1 FROM turnout_endpoints WHERE turnout_id='turnout-1' AND endpoint_id='main')`, nil},
		{`INSERT OR IGNORE INTO turnout_position_endpoints(turnout_id,position_id,endpoint_id,required_position) SELECT 'turnout-1','diverging','main','position2' WHERE EXISTS(SELECT 1 FROM turnout_positions WHERE turnout_id='turnout-1' AND position_id='diverging') AND EXISTS(SELECT 1 FROM turnout_endpoints WHERE turnout_id='turnout-1' AND endpoint_id='main')`, nil},
		{`INSERT OR IGNORE INTO routes(id,name,state,reserved_by_session) VALUES(?,?,?,?)`, []any{"route-a-b", "Voie 1 vers pleine voie", "idle", ""}},
		{`INSERT OR IGNORE INTO route_blocks(route_id,block_id) VALUES(?,?)`, []any{"route-a-b", "block-a"}},
		{`INSERT OR IGNORE INTO route_blocks(route_id,block_id) VALUES(?,?)`, []any{"route-a-b", "block-b"}},
		{`INSERT OR IGNORE INTO route_turnouts(route_id,turnout_id,required_state) SELECT 'route-a-b','turnout-1','straight' WHERE EXISTS(SELECT 1 FROM turnout_positions WHERE turnout_id='turnout-1' AND position_id='straight')`, nil},
	}
	for _, st := range stmts {
		if _, err := s.DB.ExecContext(ctx, st.q, st.args...); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) BlockForFeedback(ctx context.Context, provider string, address int) (blockID string, err error) {
	started := time.Now()
	defer func() { s.observe(ctx, "map_feedback", started, err) }()
	err = s.DB.QueryRowContext(ctx, `SELECT block_id FROM occupancy_sensor_mappings WHERE (provider_id=? OR provider_id='*') AND sensor_id=? ORDER BY provider_id DESC LIMIT 1`, provider, strconv.Itoa(address)).Scan(&blockID)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return blockID, err
}

func (s *Store) SetFeedbackMapping(ctx context.Context, provider string, address int, blockID string) error {
	if err := s.ensureDefaultOccupancyProvider(ctx, provider); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO occupancy_sensor_mappings(provider_id,sensor_id,block_id) VALUES(?,?,?) ON CONFLICT(provider_id,sensor_id) DO UPDATE SET block_id=excluded.block_id`, provider, strconv.Itoa(address), blockID)
	return err
}

func (s *Store) ReplaceLocomotives(ctx context.Context, items []model.Locomotive, replace bool) error {
	return s.DB.WithTransaction(ctx, func(tx *sqlite.Tx) error {
		if replace {
			live, err := hasRows(ctx, tx, "SELECT 1 FROM control_leases WHERE state IN ('active','stopping') LIMIT 1")
			if err != nil {
				return err
			}
			if live {
				return ErrConflict
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM control_leases`); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM locomotives`); err != nil {
				return err
			}
		}
		for _, x := range items {
			functions, err := locomotiveFunctionsJSON(x.Functions)
			if err != nil {
				return err
			}
			if !replace {
				busy, err := hasRows(ctx, tx, "SELECT 1 FROM control_leases WHERE locomotive_id=? AND state IN ('active','stopping') LIMIT 1", x.ID)
				if err != nil {
					return err
				}
				if busy {
					// An idempotent import of the current definition is safe
					// and remains compatible with export/merge while driving.
					same, err := hasRows(ctx, tx, `SELECT 1 FROM locomotives WHERE id=? AND name=? AND dcc_address=? AND address_kind=? AND speed_steps=? AND manufacturer=? AND model=? AND json(functions_json)=json(COALESCE(?,functions_json))`, x.ID, x.Name, x.DCCAddress, x.AddressKind, x.SpeedSteps, x.Manufacturer, x.Model, functions)
					if err != nil {
						return err
					}
					if !same {
						return ErrConflict
					}
					continue
				}
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO locomotives(id,name,dcc_address,address_kind,speed_steps,manufacturer,model,functions_json) VALUES(?,?,?,?,?,?,?,COALESCE(?,'[]')) ON CONFLICT(id) DO UPDATE SET name=excluded.name,dcc_address=excluded.dcc_address,address_kind=excluded.address_kind,speed_steps=excluded.speed_steps,manufacturer=excluded.manufacturer,model=excluded.model,functions_json=COALESCE(?,locomotives.functions_json)`, x.ID, x.Name, x.DCCAddress, x.AddressKind, x.SpeedSteps, x.Manufacturer, x.Model, functions, functions); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) ListFeedbackMappings(ctx context.Context) ([]model.FeedbackMapping, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT provider_id,sensor_id,block_id FROM occupancy_sensor_mappings ORDER BY provider_id,sensor_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.FeedbackMapping
	for rows.Next() {
		var x model.FeedbackMapping
		var sensorID string
		if err := rows.Scan(&x.Provider, &sensorID, &x.BlockID); err != nil {
			return nil, err
		}
		address, parseErr := strconv.Atoi(sensorID)
		if parseErr != nil {
			continue
		}
		x.Address = address
		out = append(out, x)
	}
	return out, rows.Err()
}
