package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/agm650/TrainPilot-server/internal/observability"
	"github.com/agm650/TrainPilot-server/internal/sqlite"
)

type Store struct {
	audit                       auditQueue
	logger                      *slog.Logger
	DB                          *sqlite.DB
	metrics                     *observability.Metrics
	readinessProbeFailed        atomic.Bool
	routingMu                   sync.RWMutex
	routingLeaseMu              sync.Mutex
	routingWriters              int
	routingLeaseID              uint64
	routingLeases               map[uint64]context.CancelFunc
	turnoutConfigurationMu      sync.RWMutex
	turnoutConfigurationLeaseMu sync.Mutex
	turnoutConfigurationWriters int
	turnoutConfigurationLeaseID uint64
	turnoutConfigurationLeases  map[uint64]context.CancelFunc
}

func Open(path string) (*Store, error) {
	return OpenWithJournalMode(path, "wal")
}

func OpenWithJournalMode(path, journalMode string) (*Store, error) {
	db, err := sqlite.OpenWithJournalMode(path, journalMode)
	if err != nil {
		return nil, err
	}
	s := &Store{DB: db}
	if err := s.Migrate(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	s.closeAudit()
	return s.DB.Close()
}

// CheckReady verifies the management tables and commits a small write to a
// dedicated single-row table. No application data is changed.
func (s *Store) CheckReady(ctx context.Context) (err error) {
	started := time.Now()
	defer func() {
		s.readinessProbeFailed.Store(err != nil)
		s.observe(ctx, "check_ready", started, err)
	}()
	return s.DB.WithBusyTimeout(ctx, 50*time.Millisecond, func(conn *sql.Conn) error {
		var users, sessions, leases bool
		if err := conn.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM users), EXISTS(SELECT 1 FROM sessions), EXISTS(SELECT 1 FROM control_leases)`).Scan(&users, &sessions, &leases); err != nil {
			return err
		}
		_, err := conn.ExecContext(ctx, `INSERT INTO readiness_probe(id,nonce) VALUES(1,randomblob(32))
			ON CONFLICT(id) DO UPDATE SET nonce=excluded.nonce`)
		return err
	})
}

// ReadinessProbeFailed reports a known failure until the next successful probe.
func (s *Store) ReadinessProbeFailed() bool { return s.readinessProbeFailed.Load() }

func (s *Store) SetLogger(logger *slog.Logger) { s.logger = logger }
func (s *Store) SetMetrics(metrics *observability.Metrics) {
	s.metrics = metrics
	s.DB.SetTransactionObserver(metrics)
	if metrics != nil {
		metrics.RegisterSQLiteStats(s.DB.Stats)
		metrics.RegisterAuditStats(func() (uint64, uint64, uint64, uint64) {
			v := s.AuditStats()
			return v.Queued, v.Written, v.Failed, v.Dropped
		})
		metrics.RegisterAuditAggregation(func() uint64 { return s.AuditStats().Aggregated })
	}
}

func (s *Store) observe(ctx context.Context, operation string, started time.Time, err error) {
	result := observability.Result(err)
	switch {
	case errors.Is(err, ErrNotFound):
		result = "not_found"
	case errors.Is(err, ErrConflict), errors.Is(err, ErrSessionExpired):
		result = "conflict"
	case errors.Is(err, context.Canceled):
		result = "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		result = "timeout"
	}
	duration := time.Since(started)
	if s.metrics != nil {
		s.metrics.ObserveStoreOperationResult(operation, result, duration)
	}
	if err != nil && !errors.Is(err, ErrNotFound) {
		observability.LogOperation(ctx, s.logger, "store", operation, "result", result, duration)
	}
}

func (s *Store) Migrate(ctx context.Context) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS readiness_probe (
			id INTEGER PRIMARY KEY CHECK(id=1),
			nonce BLOB NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS users (
			id TEXT PRIMARY KEY,
			username TEXT NOT NULL UNIQUE COLLATE NOCASE,
			display_name TEXT NOT NULL DEFAULT '',
			password_hash TEXT NOT NULL,
			role TEXT NOT NULL,
			enabled INTEGER NOT NULL DEFAULT 1,
			must_change_password INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			last_login_at TEXT
		)`,
		`CREATE TABLE IF NOT EXISTS sessions (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL REFERENCES users(id),
			client_id TEXT NOT NULL,
			client_name TEXT NOT NULL DEFAULT '',
			platform TEXT NOT NULL DEFAULT '',
			access_token_hash TEXT NOT NULL UNIQUE,
			refresh_token_hash TEXT NOT NULL UNIQUE,
			access_expires_at TEXT NOT NULL,
			refresh_expires_at TEXT NOT NULL,
			created_at TEXT NOT NULL,
			last_seen_at TEXT NOT NULL,
			revoked_at TEXT
		)`,
		`CREATE INDEX IF NOT EXISTS idx_sessions_access ON sessions(access_token_hash)`,
		`CREATE INDEX IF NOT EXISTS idx_sessions_refresh ON sessions(refresh_token_hash)`,
		`CREATE TABLE IF NOT EXISTS locomotives (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			dcc_address INTEGER NOT NULL,
			address_kind TEXT NOT NULL DEFAULT 'short',
			speed_steps INTEGER NOT NULL DEFAULT 128,
			manufacturer TEXT NOT NULL DEFAULT '',
			model TEXT NOT NULL DEFAULT '',
			functions_json TEXT NOT NULL DEFAULT '[]'
		)`,
		`CREATE TABLE IF NOT EXISTS control_leases (
			id TEXT PRIMARY KEY,
			locomotive_id TEXT NOT NULL REFERENCES locomotives(id),
			user_id TEXT NOT NULL REFERENCES users(id),
			session_id TEXT NOT NULL REFERENCES sessions(id),
			state TEXT NOT NULL,
			acquired_at TEXT NOT NULL,
			renewed_at TEXT NOT NULL,
			expires_at TEXT NOT NULL,
			release_after TEXT,
			release_reason TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_one_live_lease_per_loco ON control_leases(locomotive_id) WHERE state IN ('active','stopping')`,
		`CREATE TABLE IF NOT EXISTS blocks (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			occupied INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE TABLE IF NOT EXISTS feedback_mappings (
			provider TEXT NOT NULL,
			address INTEGER NOT NULL,
			block_id TEXT NOT NULL REFERENCES blocks(id) ON DELETE CASCADE,
			PRIMARY KEY(provider, address)
		)`,
		`CREATE TABLE IF NOT EXISTS occupancy_providers (
			id TEXT PRIMARY KEY,
			type TEXT NOT NULL,
			priority INTEGER NOT NULL CHECK(priority BETWEEN 0 AND 100),
			required INTEGER NOT NULL CHECK(required IN (0,1)),
			stale_after_ns INTEGER NOT NULL CHECK(stale_after_ns >= 0),
			freshness_required INTEGER NOT NULL CHECK(freshness_required IN (0,1)),
			CHECK(freshness_required = 0 OR stale_after_ns > 0)
		)`,
		`CREATE TABLE IF NOT EXISTS occupancy_sensor_mappings (
			provider_id TEXT NOT NULL REFERENCES occupancy_providers(id) ON DELETE CASCADE,
			sensor_id TEXT NOT NULL,
			block_id TEXT NOT NULL REFERENCES blocks(id) ON DELETE CASCADE,
			required INTEGER CHECK(required IN (0,1)),
			priority INTEGER CHECK(priority BETWEEN 0 AND 100),
			PRIMARY KEY(provider_id, sensor_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_occupancy_sensor_mappings_block ON occupancy_sensor_mappings(block_id, provider_id, sensor_id)`,
		`CREATE TABLE IF NOT EXISTS turnouts (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			dcc_address INTEGER NOT NULL,
			desired_state TEXT NOT NULL DEFAULT 'straight',
			reported_state TEXT NOT NULL DEFAULT 'unknown',
			kind TEXT NOT NULL DEFAULT 'simple',
			desired_position TEXT NOT NULL DEFAULT '',
			reported_position TEXT NOT NULL DEFAULT '',
			pending INTEGER NOT NULL DEFAULT 0,
			reported_status TEXT NOT NULL DEFAULT 'unknown',
			quality TEXT NOT NULL DEFAULT '',
			command_status TEXT NOT NULL DEFAULT 'idle'
		)`,
		`CREATE TABLE IF NOT EXISTS turnout_endpoints (
			turnout_id TEXT NOT NULL REFERENCES turnouts(id) ON DELETE CASCADE,
			endpoint_id TEXT NOT NULL,
			linear_address INTEGER NOT NULL CHECK(linear_address >= 1),
			inverted INTEGER NOT NULL DEFAULT 0,
			ordinal INTEGER NOT NULL,
			PRIMARY KEY(turnout_id, endpoint_id),
			UNIQUE(turnout_id, linear_address),
			UNIQUE(turnout_id, ordinal)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_turnout_endpoints_address ON turnout_endpoints(linear_address, turnout_id)`,
		`CREATE TABLE IF NOT EXISTS turnout_initialization (turnout_id TEXT PRIMARY KEY REFERENCES turnouts(id) ON DELETE CASCADE,steps_json TEXT NOT NULL)`,
		// No foreign key to endpoints: retired associations must reserve their IDs
		// and retain provenance when a layout is replaced or an endpoint removed.
		`CREATE TABLE IF NOT EXISTS dccex_turnout_bindings (
			station_identity TEXT NOT NULL,
			turnout_id TEXT NOT NULL,
			endpoint_id TEXT NOT NULL,
			object_id INTEGER NOT NULL CHECK(object_id BETWEEN 1 AND 32767),
			linear_address INTEGER NOT NULL CHECK(linear_address BETWEEN 1 AND 2040),
			revision INTEGER NOT NULL CHECK(revision >= 1),
			created_address INTEGER NOT NULL DEFAULT 0 CHECK(created_address BETWEEN 0 AND 2040),
			active INTEGER NOT NULL CHECK(active IN (0,1)),
			PRIMARY KEY(station_identity, turnout_id, endpoint_id),
			UNIQUE(station_identity, object_id)
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_dccex_active_address ON dccex_turnout_bindings(station_identity,linear_address) WHERE active=1`,
		`CREATE TABLE IF NOT EXISTS turnout_positions (
			turnout_id TEXT NOT NULL REFERENCES turnouts(id) ON DELETE CASCADE,
			position_id TEXT NOT NULL,
			label TEXT NOT NULL DEFAULT '',
			ordinal INTEGER NOT NULL,
			PRIMARY KEY(turnout_id, position_id),
			UNIQUE(turnout_id, ordinal)
		)`,
		`CREATE TABLE IF NOT EXISTS turnout_position_endpoints (
			turnout_id TEXT NOT NULL,
			position_id TEXT NOT NULL,
			endpoint_id TEXT NOT NULL,
			required_position TEXT NOT NULL CHECK(required_position IN ('position1','position2')),
			PRIMARY KEY(turnout_id, position_id, endpoint_id),
			FOREIGN KEY(turnout_id, position_id) REFERENCES turnout_positions(turnout_id, position_id) ON DELETE CASCADE,
			FOREIGN KEY(turnout_id, endpoint_id) REFERENCES turnout_endpoints(turnout_id, endpoint_id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS topology_nodes (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL DEFAULT '',
			kind TEXT NOT NULL CHECK(kind IN ('joint','buffer','boundary'))
		)`,
		`CREATE TABLE IF NOT EXISTS track_sections (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL DEFAULT '',
			node_a_id TEXT NOT NULL REFERENCES topology_nodes(id),
			node_b_id TEXT NOT NULL REFERENCES topology_nodes(id),
			length_mm INTEGER NOT NULL DEFAULT 0 CHECK(length_mm >= 0),
			CHECK(node_a_id <> node_b_id)
		)`,
		`CREATE TABLE IF NOT EXISTS turnout_topologies (
			turnout_id TEXT PRIMARY KEY REFERENCES turnouts(id)
		)`,
		`CREATE TABLE IF NOT EXISTS turnout_topology_ports (
			turnout_id TEXT NOT NULL REFERENCES turnout_topologies(turnout_id) ON DELETE CASCADE,
			port_id TEXT NOT NULL,
			node_id TEXT NOT NULL REFERENCES topology_nodes(id),
			ordinal INTEGER NOT NULL CHECK(ordinal >= 0),
			PRIMARY KEY(turnout_id, port_id),
			UNIQUE(turnout_id, ordinal)
		)`,
		`CREATE TABLE IF NOT EXISTS turnout_topology_positions (
			turnout_id TEXT NOT NULL REFERENCES turnout_topologies(turnout_id) ON DELETE CASCADE,
			position_id TEXT NOT NULL,
			ordinal INTEGER NOT NULL CHECK(ordinal >= 0),
			PRIMARY KEY(turnout_id, position_id),
			UNIQUE(turnout_id, ordinal)
		)`,
		`CREATE TABLE IF NOT EXISTS turnout_topology_connections (
			turnout_id TEXT NOT NULL,
			position_id TEXT NOT NULL,
			port_a_id TEXT NOT NULL,
			port_b_id TEXT NOT NULL,
			ordinal INTEGER NOT NULL CHECK(ordinal >= 0),
			PRIMARY KEY(turnout_id, position_id, port_a_id, port_b_id),
			UNIQUE(turnout_id, position_id, ordinal),
			CHECK(port_a_id <> port_b_id),
			FOREIGN KEY(turnout_id, position_id) REFERENCES turnout_topology_positions(turnout_id, position_id) ON DELETE CASCADE,
			FOREIGN KEY(turnout_id, port_a_id) REFERENCES turnout_topology_ports(turnout_id, port_id) ON DELETE CASCADE,
			FOREIGN KEY(turnout_id, port_b_id) REFERENCES turnout_topology_ports(turnout_id, port_id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS block_track_sections (
			block_id TEXT NOT NULL REFERENCES blocks(id) ON DELETE CASCADE,
			track_section_id TEXT NOT NULL REFERENCES track_sections(id) ON DELETE CASCADE,
			PRIMARY KEY(block_id, track_section_id),
			UNIQUE(track_section_id)
		)`,
		`CREATE TABLE IF NOT EXISTS block_turnouts (
			block_id TEXT NOT NULL REFERENCES blocks(id) ON DELETE CASCADE,
			turnout_id TEXT NOT NULL REFERENCES turnout_topologies(turnout_id) ON DELETE CASCADE,
			PRIMARY KEY(block_id, turnout_id),
			UNIQUE(turnout_id)
		)`,
		`CREATE TABLE IF NOT EXISTS layout_presentation (
			id INTEGER PRIMARY KEY CHECK(id = 1),
			coordinate_system TEXT NOT NULL,
			grid_spacing REAL NOT NULL CHECK(grid_spacing > 0)
		)`,
		`CREATE TABLE IF NOT EXISTS layout_node_positions (
			node_id TEXT PRIMARY KEY REFERENCES topology_nodes(id) ON DELETE CASCADE,
			x REAL NOT NULL,
			y REAL NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS layout_track_paths (
			track_section_id TEXT PRIMARY KEY REFERENCES track_sections(id) ON DELETE CASCADE,
			segments_json TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS layout_turnout_positions (
			turnout_id TEXT PRIMARY KEY REFERENCES turnouts(id) ON DELETE CASCADE,
			x REAL NOT NULL,
			y REAL NOT NULL,
			rotation_degrees REAL NOT NULL,
			mirrored INTEGER NOT NULL CHECK(mirrored IN (0,1))
		)`,
		`CREATE TABLE IF NOT EXISTS layout_block_styles (
			block_id TEXT PRIMARY KEY REFERENCES blocks(id) ON DELETE CASCADE,
			color TEXT NOT NULL,
			opacity REAL NOT NULL CHECK(opacity BETWEEN 0 AND 1)
		)`,
		`CREATE TABLE IF NOT EXISTS routes (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			state TEXT NOT NULL DEFAULT 'idle',
			reserved_by_session TEXT NOT NULL DEFAULT '',
			entry_node_id TEXT NOT NULL DEFAULT '',
			exit_node_id TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS route_blocks (
			route_id TEXT NOT NULL REFERENCES routes(id) ON DELETE CASCADE,
			block_id TEXT NOT NULL REFERENCES blocks(id),
			PRIMARY KEY(route_id, block_id)
		)`,
		`CREATE TABLE IF NOT EXISTS route_turnouts (
			route_id TEXT NOT NULL REFERENCES routes(id) ON DELETE CASCADE,
			turnout_id TEXT NOT NULL REFERENCES turnouts(id),
			required_state TEXT NOT NULL,
			PRIMARY KEY(route_id, turnout_id)
		)`,
		`CREATE TABLE IF NOT EXISTS route_conflicts (
			route_id TEXT NOT NULL REFERENCES routes(id) ON DELETE CASCADE,
			conflict_route_id TEXT NOT NULL REFERENCES routes(id) ON DELETE CASCADE,
			PRIMARY KEY(route_id, conflict_route_id)
		)`,
		`CREATE TABLE IF NOT EXISTS audit_events (
			id TEXT PRIMARY KEY,
			occurred_at TEXT NOT NULL,
			actor_type TEXT NOT NULL,
			actor_id TEXT NOT NULL DEFAULT '',
			action TEXT NOT NULL,
			target_type TEXT NOT NULL DEFAULT '',
			target_id TEXT NOT NULL DEFAULT '',
			source TEXT NOT NULL DEFAULT '',
			details_json TEXT NOT NULL DEFAULT '{}'
		)`,
	}
	for i, stmt := range stmts {
		if _, err := s.DB.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
	}
	if err := s.migrateTurnoutSchema(ctx); err != nil {
		return err
	}
	if err := s.migrateRouteSchema(ctx); err != nil {
		return err
	}
	if err := s.migrateLocomotiveSchema(ctx); err != nil {
		return err
	}
	if err := s.migrateOccupancySchema(ctx); err != nil {
		return err
	}
	if err := s.migrateLeaseStops(ctx); err != nil {
		return err
	}
	return s.migrateSignalSchema(ctx)
}

func (s *Store) migrateLocomotiveSchema(ctx context.Context) error {
	columns, err := s.tableColumns(ctx, "locomotives")
	if err != nil {
		return fmt.Errorf("inspect locomotive schema: %w", err)
	}
	if !columns["functions_json"] {
		if _, err := s.DB.ExecContext(ctx, `ALTER TABLE locomotives ADD COLUMN functions_json TEXT NOT NULL DEFAULT '[]'`); err != nil {
			return fmt.Errorf("migrate locomotive functions: %w", err)
		}
	}
	return nil
}

func (s *Store) migrateOccupancySchema(ctx context.Context) error {
	columns, err := s.tableColumns(ctx, "occupancy_providers")
	if err != nil {
		return err
	}
	if !columns["track_power_dependent"] {
		if _, err := s.DB.ExecContext(ctx, `ALTER TABLE occupancy_providers ADD COLUMN track_power_dependent INTEGER CHECK(track_power_dependent IN (0,1))`); err != nil {
			return err
		}
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT provider,address,block_id FROM feedback_mappings ORDER BY provider,address`)
	if err != nil {
		return fmt.Errorf("list legacy feedback mappings: %w", err)
	}
	type legacyMapping struct {
		provider string
		address  int
		blockID  string
	}
	var mappings []legacyMapping
	for rows.Next() {
		var mapping legacyMapping
		if err := rows.Scan(&mapping.provider, &mapping.address, &mapping.blockID); err != nil {
			rows.Close()
			return fmt.Errorf("read legacy feedback mapping: %w", err)
		}
		mappings = append(mappings, mapping)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("list legacy feedback mappings: %w", err)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, mapping := range mappings {
		if err := s.ensureDefaultOccupancyProvider(ctx, mapping.provider); err != nil {
			return err
		}
		if _, err := s.DB.ExecContext(ctx, `
			INSERT OR IGNORE INTO occupancy_sensor_mappings(provider_id,sensor_id,block_id)
			VALUES(?,CAST(? AS TEXT),?)`, mapping.provider, mapping.address, mapping.blockID); err != nil {
			return fmt.Errorf("migrate feedback mapping %s:%d: %w", mapping.provider, mapping.address, err)
		}
	}
	if _, err := s.DB.ExecContext(ctx, `DROP TABLE feedback_mappings`); err != nil {
		return fmt.Errorf("drop legacy feedback mappings: %w", err)
	}
	return nil
}

func (s *Store) ensureDefaultOccupancyProvider(ctx context.Context, providerID string) error {
	providerType := "current-detection"
	if providerID == "simulator" {
		providerType = "simulator"
	}
	_, err := s.DB.ExecContext(ctx, `
		INSERT OR IGNORE INTO occupancy_providers(id,type,priority,required,stale_after_ns,freshness_required)
		VALUES(?,?,100,1,0,0)`, providerID, providerType)
	return err
}

func (s *Store) migrateRouteSchema(ctx context.Context) error {
	columns, err := s.tableColumns(ctx, "routes")
	if err != nil {
		return fmt.Errorf("inspect route schema: %w", err)
	}
	additions := []struct {
		name string
		sql  string
	}{
		{"entry_node_id", `ALTER TABLE routes ADD COLUMN entry_node_id TEXT NOT NULL DEFAULT ''`},
		{"exit_node_id", `ALTER TABLE routes ADD COLUMN exit_node_id TEXT NOT NULL DEFAULT ''`},
	}
	for _, addition := range additions {
		if columns[addition.name] {
			continue
		}
		if _, err := s.DB.ExecContext(ctx, addition.sql); err != nil {
			return fmt.Errorf("add routes.%s: %w", addition.name, err)
		}
	}
	return nil
}

func (s *Store) migrateTurnoutSchema(ctx context.Context) error {
	columns, err := s.tableColumns(ctx, "turnouts")
	if err != nil {
		return fmt.Errorf("inspect turnout schema: %w", err)
	}
	initializeReportedStatus := !columns["reported_status"]
	initializeQuality := !columns["quality"]
	initializeCommandStatus := !columns["command_status"]
	additions := []struct {
		name string
		sql  string
	}{
		{"kind", `ALTER TABLE turnouts ADD COLUMN kind TEXT NOT NULL DEFAULT 'simple'`},
		{"desired_position", `ALTER TABLE turnouts ADD COLUMN desired_position TEXT NOT NULL DEFAULT ''`},
		{"reported_position", `ALTER TABLE turnouts ADD COLUMN reported_position TEXT NOT NULL DEFAULT ''`},
		{"pending", `ALTER TABLE turnouts ADD COLUMN pending INTEGER NOT NULL DEFAULT 0`},
		{"reported_status", `ALTER TABLE turnouts ADD COLUMN reported_status TEXT NOT NULL DEFAULT 'unknown'`},
		{"quality", `ALTER TABLE turnouts ADD COLUMN quality TEXT NOT NULL DEFAULT ''`},
		{"command_status", `ALTER TABLE turnouts ADD COLUMN command_status TEXT NOT NULL DEFAULT 'idle'`},
	}
	for _, addition := range additions {
		if columns[addition.name] {
			continue
		}
		if _, err := s.DB.ExecContext(ctx, addition.sql); err != nil {
			return fmt.Errorf("add turnouts.%s: %w", addition.name, err)
		}
	}

	type legacyTurnout struct {
		id, desired, reported string
		address               int
		needsMigration        bool
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id,dcc_address,desired_state,reported_state FROM turnouts ORDER BY id`)
	if err != nil {
		return fmt.Errorf("list legacy turnouts: %w", err)
	}
	var legacy []legacyTurnout
	for rows.Next() {
		var item legacyTurnout
		if err := rows.Scan(&item.id, &item.address, &item.desired, &item.reported); err != nil {
			rows.Close()
			return fmt.Errorf("read legacy turnout: %w", err)
		}
		legacy = append(legacy, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("list legacy turnouts: %w", err)
	}
	rows.Close()
	for i := range legacy {
		var endpointCount int
		if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM turnout_endpoints WHERE turnout_id=?`, legacy[i].id).Scan(&endpointCount); err != nil {
			return fmt.Errorf("inspect turnout %q endpoints: %w", legacy[i].id, err)
		}
		legacy[i].needsMigration = endpointCount == 0
	}

	return s.DB.WithTransaction(ctx, func(tx *sqlite.Tx) error {
		if initializeReportedStatus {
			if _, err := tx.ExecContext(ctx, `UPDATE turnouts SET reported_status=CASE WHEN reported_position<>'' THEN 'known' ELSE 'unknown' END`); err != nil {
				return fmt.Errorf("initialize turnout runtime state: %w", err)
			}
		}
		if initializeQuality {
			if _, err := tx.ExecContext(ctx, `UPDATE turnouts SET quality=CASE WHEN reported_position<>'' THEN 'assumed' ELSE '' END`); err != nil {
				return fmt.Errorf("initialize turnout quality: %w", err)
			}
		}
		if initializeCommandStatus {
			if _, err := tx.ExecContext(ctx, `UPDATE turnouts SET command_status=CASE WHEN pending<>0 THEN 'pending' WHEN desired_position<>'' AND desired_position=reported_position THEN 'succeeded' ELSE 'idle' END`); err != nil {
				return fmt.Errorf("initialize turnout command status: %w", err)
			}
		}
		for _, item := range legacy {
			if !item.needsMigration {
				continue
			}
			desired := legacyPosition(item.desired)
			reported := legacyPosition(item.reported)
			reportedStatus := "unknown"
			quality := ""
			if reported != "" {
				reportedStatus = "known"
				quality = "assumed"
			}
			commandStatus := "idle"
			if desired != "" && desired == reported {
				commandStatus = "succeeded"
			}
			if _, err := tx.ExecContext(ctx, `UPDATE turnouts SET kind=CASE WHEN kind='' THEN 'simple' ELSE kind END,desired_position=CASE WHEN desired_position='' THEN ? ELSE desired_position END,reported_position=CASE WHEN reported_position='' THEN ? ELSE reported_position END,reported_status=?,quality=?,command_status=? WHERE id=?`, desired, reported, reportedStatus, quality, commandStatus, item.id); err != nil {
				return fmt.Errorf("migrate turnout %q state: %w", item.id, err)
			}
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO turnout_endpoints(turnout_id,endpoint_id,linear_address,inverted,ordinal) VALUES(?,?,?,0,0)`, item.id, "main", item.address); err != nil {
				return fmt.Errorf("migrate turnout %q endpoint: %w", item.id, err)
			}
			for ordinal, position := range []struct {
				id       string
				required string
			}{{"straight", "position1"}, {"diverging", "position2"}} {
				if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO turnout_positions(turnout_id,position_id,label,ordinal) VALUES(?,?,?,?)`, item.id, position.id, "", ordinal); err != nil {
					return fmt.Errorf("migrate turnout %q position %q: %w", item.id, position.id, err)
				}
				if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO turnout_position_endpoints(turnout_id,position_id,endpoint_id,required_position) VALUES(?,?,?,?)`, item.id, position.id, "main", position.required); err != nil {
					return fmt.Errorf("migrate turnout %q vector %q: %w", item.id, position.id, err)
				}
			}
		}
		return nil
	})
}

func (s *Store) tableColumns(ctx context.Context, table string) (map[string]bool, error) {
	rows, err := s.DB.QueryContext(ctx, `PRAGMA table_info(`+table+`)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns := map[string]bool{}
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			return nil, err
		}
		columns[name] = true
	}
	return columns, rows.Err()
}

func legacyPosition(value string) string {
	if value == "straight" || value == "diverging" {
		return value
	}
	return ""
}

func parseTime(value string) (time.Time, error) { return time.Parse(time.RFC3339Nano, value) }
func nullableTime(value sql.NullString) (*time.Time, error) {
	if !value.Valid {
		return nil, nil
	}
	t, err := parseTime(value.String)
	if err != nil {
		return nil, err
	}
	return &t, nil
}
func timeText(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

var ErrNotFound = errors.New("not found")
var ErrConflict = errors.New("conflict")
var ErrRouteOccupied = errors.New("route contains an occupied block")
var ErrRouteOccupancyUnknown = errors.New("route contains a block with unknown occupancy")
var ErrRouteConflict = errors.New("route conflicts with another reserved or active route")
var ErrTurnoutConfigurationPending = fmt.Errorf("%w: turnout configuration is pending", ErrConflict)
var ErrAccessoryAddressConflict = fmt.Errorf("%w: accessory address is already assigned", ErrConflict)
