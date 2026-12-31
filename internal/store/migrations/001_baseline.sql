CREATE TABLE audit_events (
			id TEXT PRIMARY KEY,
			occurred_at TEXT NOT NULL,
			actor_type TEXT NOT NULL,
			actor_id TEXT NOT NULL DEFAULT '',
			action TEXT NOT NULL,
			target_type TEXT NOT NULL DEFAULT '',
			target_id TEXT NOT NULL DEFAULT '',
			source TEXT NOT NULL DEFAULT '',
			details_json TEXT NOT NULL DEFAULT '{}'
		);

CREATE TABLE block_track_sections (
			block_id TEXT NOT NULL REFERENCES blocks(id) ON DELETE CASCADE,
			track_section_id TEXT NOT NULL REFERENCES track_sections(id) ON DELETE CASCADE,
			PRIMARY KEY(block_id, track_section_id),
			UNIQUE(track_section_id)
		);

CREATE TABLE block_turnouts (
			block_id TEXT NOT NULL REFERENCES blocks(id) ON DELETE CASCADE,
			turnout_id TEXT NOT NULL REFERENCES turnout_topologies(turnout_id) ON DELETE CASCADE,
			PRIMARY KEY(block_id, turnout_id),
			UNIQUE(turnout_id)
		);

CREATE TABLE blocks (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			occupied INTEGER NOT NULL DEFAULT 0
		);

CREATE TABLE control_leases (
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
		);

CREATE TABLE dccex_turnout_bindings (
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
		);

CREATE TABLE layout_block_styles (
			block_id TEXT PRIMARY KEY REFERENCES blocks(id) ON DELETE CASCADE,
			color TEXT NOT NULL,
			opacity REAL NOT NULL CHECK(opacity BETWEEN 0 AND 1)
		);

CREATE TABLE layout_node_positions (
			node_id TEXT PRIMARY KEY REFERENCES topology_nodes(id) ON DELETE CASCADE,
			x REAL NOT NULL,
			y REAL NOT NULL
		);

CREATE TABLE layout_presentation (
			id INTEGER PRIMARY KEY CHECK(id = 1),
			coordinate_system TEXT NOT NULL,
			grid_spacing REAL NOT NULL CHECK(grid_spacing > 0)
		);

CREATE TABLE layout_signal_anchors(
			 signal_id TEXT PRIMARY KEY REFERENCES layout_signal_positions(signal_id) ON DELETE CASCADE,
			 anchor_json TEXT NOT NULL
			);

CREATE TABLE layout_signal_positions(
			 signal_id TEXT PRIMARY KEY REFERENCES signals(id) DEFERRABLE INITIALLY DEFERRED,
			 x REAL NOT NULL,y REAL NOT NULL,rotation_degrees REAL NOT NULL,mirrored INTEGER NOT NULL
			);

CREATE TABLE layout_track_paths (
			track_section_id TEXT PRIMARY KEY REFERENCES track_sections(id) ON DELETE CASCADE,
			segments_json TEXT NOT NULL
		);

CREATE TABLE layout_turnout_positions (
			turnout_id TEXT PRIMARY KEY REFERENCES turnouts(id) ON DELETE CASCADE,
			x REAL NOT NULL,
			y REAL NOT NULL,
			rotation_degrees REAL NOT NULL,
			mirrored INTEGER NOT NULL CHECK(mirrored IN (0,1))
		);

CREATE TABLE lease_function_offs (
            lease_id TEXT NOT NULL REFERENCES control_leases(id) ON DELETE CASCADE,
            address INTEGER NOT NULL, number INTEGER NOT NULL,
            PRIMARY KEY(lease_id,number));

CREATE TABLE locomotives (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			dcc_address INTEGER NOT NULL,
			address_kind TEXT NOT NULL DEFAULT 'short',
			speed_steps INTEGER NOT NULL DEFAULT 128,
			manufacturer TEXT NOT NULL DEFAULT '',
			model TEXT NOT NULL DEFAULT '',
			functions_json TEXT NOT NULL DEFAULT '[]'
		);

CREATE TABLE occupancy_providers (
			id TEXT PRIMARY KEY,
			type TEXT NOT NULL,
			priority INTEGER NOT NULL CHECK(priority BETWEEN 0 AND 100),
			required INTEGER NOT NULL CHECK(required IN (0,1)),
			stale_after_ns INTEGER NOT NULL CHECK(stale_after_ns >= 0),
			freshness_required INTEGER NOT NULL CHECK(freshness_required IN (0,1)), track_power_dependent INTEGER CHECK(track_power_dependent IN (0,1)),
			CHECK(freshness_required = 0 OR stale_after_ns > 0)
		);

CREATE TABLE occupancy_sensor_mappings (
			provider_id TEXT NOT NULL REFERENCES occupancy_providers(id) ON DELETE CASCADE,
			sensor_id TEXT NOT NULL,
			block_id TEXT NOT NULL REFERENCES blocks(id) ON DELETE CASCADE,
			required INTEGER CHECK(required IN (0,1)),
			priority INTEGER CHECK(priority BETWEEN 0 AND 100),
			PRIMARY KEY(provider_id, sensor_id)
		);

CREATE TABLE readiness_probe (
			id INTEGER PRIMARY KEY CHECK(id=1),
			nonce BLOB NOT NULL
		);

CREATE TABLE route_blocks (
			route_id TEXT NOT NULL REFERENCES routes(id) ON DELETE CASCADE,
			block_id TEXT NOT NULL REFERENCES blocks(id),
			PRIMARY KEY(route_id, block_id)
		);

CREATE TABLE route_conflicts (
			route_id TEXT NOT NULL REFERENCES routes(id) ON DELETE CASCADE,
			conflict_route_id TEXT NOT NULL REFERENCES routes(id) ON DELETE CASCADE,
			PRIMARY KEY(route_id, conflict_route_id)
		);

CREATE TABLE route_turnouts (
			route_id TEXT NOT NULL REFERENCES routes(id) ON DELETE CASCADE,
			turnout_id TEXT NOT NULL REFERENCES turnouts(id),
			required_state TEXT NOT NULL,
			PRIMARY KEY(route_id, turnout_id)
		);

CREATE TABLE routes (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			state TEXT NOT NULL DEFAULT 'idle',
			reserved_by_session TEXT NOT NULL DEFAULT '',
			entry_node_id TEXT NOT NULL DEFAULT '',
			exit_node_id TEXT NOT NULL DEFAULT ''
		);

CREATE TABLE sessions (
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
		);

CREATE TABLE signal_decoder_profiles(id TEXT PRIMARY KEY, definition_json TEXT NOT NULL);

CREATE TABLE signal_profiles(id TEXT PRIMARY KEY, definition_json TEXT NOT NULL);

CREATE TABLE signals(
			 id TEXT PRIMARY KEY,
			 profile_id TEXT NOT NULL REFERENCES signal_profiles(id) ON DELETE RESTRICT,
			 block_id TEXT NOT NULL REFERENCES blocks(id) DEFERRABLE INITIALLY DEFERRED,
			 section_id TEXT NOT NULL REFERENCES track_sections(id) DEFERRABLE INITIALLY DEFERRED,
			 entry_node_id TEXT NOT NULL REFERENCES topology_nodes(id) DEFERRABLE INITIALLY DEFERRED,
			 downstream_signal_id TEXT REFERENCES signals(id) DEFERRABLE INITIALLY DEFERRED,
			 endpoint_kind TEXT NOT NULL,
			 linear_address INTEGER NOT NULL CHECK(linear_address BETWEEN 1 AND 2040),
			 definition_json TEXT NOT NULL,
			 UNIQUE(endpoint_kind,linear_address)
			);

CREATE TABLE topology_nodes (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL DEFAULT '',
			kind TEXT NOT NULL CHECK(kind IN ('joint','buffer','boundary'))
		);

CREATE TABLE track_sections (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL DEFAULT '',
			node_a_id TEXT NOT NULL REFERENCES topology_nodes(id),
			node_b_id TEXT NOT NULL REFERENCES topology_nodes(id),
			length_mm INTEGER NOT NULL DEFAULT 0 CHECK(length_mm >= 0),
			CHECK(node_a_id <> node_b_id)
		);

CREATE TABLE turnout_endpoints (
			turnout_id TEXT NOT NULL REFERENCES turnouts(id) ON DELETE CASCADE,
			endpoint_id TEXT NOT NULL,
			linear_address INTEGER NOT NULL CHECK(linear_address >= 1),
			inverted INTEGER NOT NULL DEFAULT 0,
			ordinal INTEGER NOT NULL,
			PRIMARY KEY(turnout_id, endpoint_id),
			UNIQUE(turnout_id, linear_address),
			UNIQUE(turnout_id, ordinal)
		);

CREATE TABLE turnout_initialization (turnout_id TEXT PRIMARY KEY REFERENCES turnouts(id) ON DELETE CASCADE,steps_json TEXT NOT NULL);

CREATE TABLE turnout_position_endpoints (
			turnout_id TEXT NOT NULL,
			position_id TEXT NOT NULL,
			endpoint_id TEXT NOT NULL,
			required_position TEXT NOT NULL CHECK(required_position IN ('position1','position2')),
			PRIMARY KEY(turnout_id, position_id, endpoint_id),
			FOREIGN KEY(turnout_id, position_id) REFERENCES turnout_positions(turnout_id, position_id) ON DELETE CASCADE,
			FOREIGN KEY(turnout_id, endpoint_id) REFERENCES turnout_endpoints(turnout_id, endpoint_id) ON DELETE CASCADE
		);

CREATE TABLE turnout_positions (
			turnout_id TEXT NOT NULL REFERENCES turnouts(id) ON DELETE CASCADE,
			position_id TEXT NOT NULL,
			label TEXT NOT NULL DEFAULT '',
			ordinal INTEGER NOT NULL,
			PRIMARY KEY(turnout_id, position_id),
			UNIQUE(turnout_id, ordinal)
		);

CREATE TABLE turnout_topologies (
			turnout_id TEXT PRIMARY KEY REFERENCES turnouts(id)
		);

CREATE TABLE turnout_topology_connections (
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
		);

CREATE TABLE turnout_topology_ports (
			turnout_id TEXT NOT NULL REFERENCES turnout_topologies(turnout_id) ON DELETE CASCADE,
			port_id TEXT NOT NULL,
			node_id TEXT NOT NULL REFERENCES topology_nodes(id),
			ordinal INTEGER NOT NULL CHECK(ordinal >= 0),
			PRIMARY KEY(turnout_id, port_id),
			UNIQUE(turnout_id, ordinal)
		);

CREATE TABLE turnout_topology_positions (
			turnout_id TEXT NOT NULL REFERENCES turnout_topologies(turnout_id) ON DELETE CASCADE,
			position_id TEXT NOT NULL,
			ordinal INTEGER NOT NULL CHECK(ordinal >= 0),
			PRIMARY KEY(turnout_id, position_id),
			UNIQUE(turnout_id, ordinal)
		);

CREATE TABLE turnouts (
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
		);

CREATE TABLE users (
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
		);

CREATE UNIQUE INDEX idx_dccex_active_address ON dccex_turnout_bindings(station_identity,linear_address) WHERE active=1;

CREATE INDEX idx_occupancy_sensor_mappings_block ON occupancy_sensor_mappings(block_id, provider_id, sensor_id);

CREATE UNIQUE INDEX idx_one_live_lease_per_loco ON control_leases(locomotive_id) WHERE state IN ('active','stopping');

CREATE INDEX idx_sessions_access ON sessions(access_token_hash);

CREATE INDEX idx_sessions_refresh ON sessions(refresh_token_hash);

CREATE INDEX idx_turnout_endpoints_address ON turnout_endpoints(linear_address, turnout_id);

