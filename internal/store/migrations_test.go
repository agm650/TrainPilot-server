package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/sqlite"
)

func schemaDataSnapshot(t *testing.T, db *sqlite.DB) map[string][]string {
	t.Helper()
	ctx := context.Background()
	rows, err := db.QueryContext(ctx, "SELECT name,sql FROM sqlite_schema WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name")
	if err != nil {
		t.Fatal(err)
	}
	result := map[string][]string{}
	var tables []string
	for rows.Next() {
		var name, sql string
		if err := rows.Scan(&name, &sql); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, name)
		result["schema/"+name] = []string{sql}
	}
	readErr := rows.Err()
	closeErr := rows.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		t.Fatal(err)
	}
	for _, table := range tables {
		rows, err := db.QueryContext(ctx, `SELECT * FROM "`+strings.ReplaceAll(table, `"`, `""`)+`"`)
		if err != nil {
			t.Fatal(err)
		}
		cols, err := rows.Columns()
		if err != nil {
			t.Fatal(err)
		}
		var records []string
		for rows.Next() {
			values := make([]any, len(cols))
			dest := make([]any, len(cols))
			for i := range values {
				dest[i] = &values[i]
			}
			if err := rows.Scan(dest...); err != nil {
				t.Fatal(err)
			}
			data, err := json.Marshal(values)
			if err != nil {
				t.Fatal(err)
			}
			records = append(records, string(data))
		}
		readErr := rows.Err()
		closeErr := rows.Close()
		if err := errors.Join(readErr, closeErr); err != nil {
			t.Fatal(err)
		}
		slices.Sort(records)
		result[table] = records
	}
	return result
}

func assertRejectedSchemaUnchanged(t *testing.T, s *Store) {
	t.Helper()
	ctx := context.Background()
	before := schemaDataSnapshot(t, s.DB)
	version, err := schemaVersion(ctx, s.DB)
	if err != nil {
		t.Fatal(err)
	}
	fingerprint, _, err := schemaFingerprint(ctx, s.DB)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx); !errors.Is(err, ErrUnsupportedSchema) {
		t.Fatalf("unsupported schema admitted: %v", err)
	}
	afterVersion, err := schemaVersion(ctx, s.DB)
	if err != nil {
		t.Fatal(err)
	}
	afterFingerprint, _, err := schemaFingerprint(ctx, s.DB)
	if err != nil {
		t.Fatal(err)
	}
	if version != afterVersion || fingerprint != afterFingerprint || !reflect.DeepEqual(before, schemaDataSnapshot(t, s.DB)) {
		t.Fatal("rejected database was modified")
	}
}

func assertMigrationIntegrity(t *testing.T, s *Store) {
	t.Helper()
	ctx := context.Background()
	var result string
	if err := s.DB.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&result); err != nil || result != "ok" {
		t.Fatalf("integrity=%s err=%v", result, err)
	}
	if err := s.DB.WithTransaction(ctx, func(tx *sqlite.Tx) error { return migrationIntegrity(ctx, tx) }); err != nil {
		t.Fatal(err)
	}
}

func seedMigrationBaseline(t *testing.T, db *sqlite.DB) *Store {
	t.Helper()
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, baselineSchemaSQL); err != nil {
		t.Fatal(err)
	}
	s := &Store{DB: db}
	if err := s.SeedDemo(ctx); err != nil {
		t.Fatal(err)
	}
	l := decoderLayout()
	l.Turnouts = []model.Turnout{persistedThreeWayTurnout()}
	l.Routes = []model.RouteDefinition{{ID: "baseline-route", Name: "Baseline route", EntryNodeID: "a", ExitNodeID: "c", BlockIDs: []string{"block", "block-b"}}}
	independent := false
	l.OccupancyProviders = []model.OccupancyProvider{{ID: "vision", Type: "vision", Required: true, TrackPowerDependent: &independent}}
	l.OccupancySensorMappings = []model.OccupancySensorMapping{{ProviderID: "vision", SensorID: "one", BlockID: "block"}}
	if err := s.ImportLayout(ctx, l, true); err != nil {
		t.Fatal(err)
	}
	bindings, err := s.SyncDCCEXTurnoutBindings(ctx, "baseline", nil)
	if err != nil || len(bindings) == 0 {
		t.Fatalf("bindings=%v err=%v", bindings, err)
	}
	for _, binding := range bindings {
		if err := s.ConfirmDCCEXTurnoutDeclaration(ctx, binding); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	if err := s.CreateUser(ctx, model.User{ID: "baseline-user", Username: "baseline", Role: model.RoleAdministrator, Enabled: true, CreatedAt: now, UpdatedAt: now}, "fixture-hash"); err != nil {
		t.Fatal(err)
	}
	session := model.Session{ID: "baseline-session", UserID: "baseline-user", ClientID: "fixture", AccessHash: "access", RefreshHash: "refresh", AccessExpiry: now.Add(time.Hour), RefreshExpiry: now.Add(time.Hour), CreatedAt: now, LastSeenAt: now}
	if err := s.CreateSession(ctx, session); err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{"loco-bb26001", "loco-cc72030"} {
		lease := model.ControlLease{ID: fmt.Sprintf("baseline-lease-%d", i), LocomotiveID: id, UserID: session.UserID, SessionID: session.ID, State: model.LeaseActive, AcquiredAt: now, RenewedAt: now, ExpiresAt: now.Add(15 * time.Second)}
		if i == 1 {
			lease.State = model.LeaseStopping
			lease.ReleaseReason = "fixture_stop"
		}
		if err := s.CreateLease(ctx, lease); err != nil {
			t.Fatal(err)
		}
	}
	for _, query := range []string{
		"INSERT INTO lease_function_offs(lease_id,address,number) VALUES('baseline-lease-1',7203,2)",
		"INSERT INTO audit_events(id,occurred_at,actor_type,action) VALUES('baseline-audit','2026-12-30T00:00:00Z','system','fixture')",
	} {
		if _, err := db.ExecContext(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.CheckReady(ctx); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSchemaAdoptsApplication120WithoutDataOrDDLChanges(t *testing.T) {
	for _, mode := range []string{"wal", "memory"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			path := filepath.Join(t.TempDir(), "baseline.db")
			raw, err := sqlite.OpenWithJournalMode(path, mode)
			if err != nil {
				t.Fatal(err)
			}
			seedMigrationBaseline(t, raw)
			before := schemaDataSnapshot(t, raw)
			fingerprint, count, err := schemaFingerprint(ctx, raw)
			if err != nil || fingerprint != baselineSchemaFingerprint || count != 44 {
				t.Fatalf("baseline fingerprint=%s objects=%d err=%v", fingerprint, count, err)
			}
			var schemaBefore int
			if err := raw.QueryRowContext(ctx, "PRAGMA schema_version").Scan(&schemaBefore); err != nil {
				t.Fatal(err)
			}
			if err := raw.Close(); err != nil {
				t.Fatal(err)
			}
			reopened, err := sqlite.OpenWithJournalMode(path, mode)
			if err != nil {
				t.Fatal(err)
			}
			s := &Store{DB: reopened}
			defer s.Close()
			baseline := []sqliteMigration{{version: 1, sql: baselineSchemaSQL}}
			if err := s.runSQLiteMigrations(ctx, baseline); err != nil {
				t.Fatal(err)
			}
			version, err := schemaVersion(ctx, s.DB)
			if err != nil || version != 1 {
				t.Fatalf("version=%d err=%v", version, err)
			}
			if !reflect.DeepEqual(before, schemaDataSnapshot(t, s.DB)) {
				t.Fatal("adoption modified persisted data")
			}
			var schemaAfter int
			if err := s.DB.QueryRowContext(ctx, "PRAGMA schema_version").Scan(&schemaAfter); err != nil || schemaBefore != schemaAfter {
				t.Fatalf("adoption executed DDL: before=%d after=%d err=%v", schemaBefore, schemaAfter, err)
			}
			// A second pass must work when writes and DDL are forbidden.
			if _, err := s.DB.ExecContext(ctx, "PRAGMA query_only=ON"); err != nil {
				t.Fatal(err)
			}
			if err := s.runSQLiteMigrations(ctx, baseline); err != nil {
				t.Fatal("reopening needs writes", err)
			}
			if _, err := s.DB.ExecContext(ctx, "PRAGMA query_only=OFF"); err != nil {
				t.Fatal(err)
			}
			assertMigrationIntegrity(t, s)
		})
	}
}

func TestSchemaFreshDatabaseMatchesFrozenBaseline(t *testing.T) {
	raw, err := sqlite.Open(filepath.Join(t.TempDir(), "fresh.db"))
	if err != nil {
		t.Fatal(err)
	}
	s := &Store{DB: raw}
	defer s.Close()
	if err := s.runSQLiteMigrations(context.Background(), []sqliteMigration{{version: 1, sql: baselineSchemaSQL}}); err != nil {
		t.Fatal(err)
	}
	fingerprint, count, err := schemaFingerprint(context.Background(), s.DB)
	// Captured before replacing the old migrator, from d3b4e7b's schema.
	if err != nil || fingerprint != "7e4ba17eb73715d1b2399ada8511f679b52f4fa77edfdad4a2e2b1a36eeff2a0" || count != 44 {
		t.Fatalf("schema changed: %s objects=%d err=%v", fingerprint, count, err)
	}
	assertMigrationIntegrity(t, s)
}

func TestSchemaRejectsExperimentalVariantsAndDrift(t *testing.T) {
	for _, query := range []string{"DROP TABLE signal_decoder_profiles", "DROP TABLE signals; DROP TABLE signal_profiles", "ALTER TABLE occupancy_providers DROP COLUMN track_power_dependent", "DROP INDEX idx_one_live_lease_per_loco"} {
		t.Run(query, func(t *testing.T) {
			raw, err := sqlite.Open(filepath.Join(t.TempDir(), "variant.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer raw.Close()
			if _, err := raw.ExecContext(context.Background(), baselineSchemaSQL); err != nil {
				t.Fatal(err)
			}
			if _, err := raw.ExecContext(context.Background(), query); err != nil {
				t.Fatal(err)
			}
			assertRejectedSchemaUnchanged(t, &Store{DB: raw})
		})
	}
	s, err := Open(filepath.Join(t.TempDir(), "drift.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.DB.ExecContext(context.Background(), "DROP TABLE signal_decoder_profiles"); err != nil {
		t.Fatal(err)
	}
	assertRejectedSchemaUnchanged(t, s)
}

func TestSchemaFutureVersionIsRejectedWithoutMutation(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "future.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.ExecContext(ctx, "PRAGMA user_version=999"); err != nil {
		t.Fatal(err)
	}
	before := schemaDataSnapshot(t, s.DB)
	if err := s.Migrate(ctx); !errors.Is(err, ErrFutureSchema) {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, schemaDataSnapshot(t, s.DB)) {
		t.Fatal("future schema modified")
	}
	s.Close()
	if future, err := Open(path); !errors.Is(err, ErrFutureSchema) {
		if future != nil {
			future.Close()
		}
		t.Fatalf("future open: %v", err)
	}
	raw, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	version, err := schemaVersion(ctx, raw)
	if err != nil || version != 999 || !reflect.DeepEqual(before, schemaDataSnapshot(t, raw)) {
		t.Fatalf("rejected future changed: version=%d err=%v", version, err)
	}
}

func TestSchemaFailedInitialMigrationRollsBackAndCanRestart(t *testing.T) {
	raw, err := sqlite.Open(filepath.Join(t.TempDir(), "interrupted.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	s := &Store{DB: raw}
	ctx := context.Background()
	err = s.runSQLiteMigrations(ctx, []sqliteMigration{{version: 1, name: "fault", sql: "CREATE TABLE partial(id INTEGER); INSERT INTO missing VALUES(1)"}})
	if err == nil {
		t.Fatal("failure not injected")
	}
	version, err := schemaVersion(ctx, raw)
	if err != nil || version != 0 {
		t.Fatalf("failed migration version=%d err=%v", version, err)
	}
	_, count, err := schemaFingerprint(ctx, raw)
	if err != nil || count != 0 {
		t.Fatalf("partial DDL remains: count=%d err=%v", count, err)
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal("restart", err)
	}
	assertMigrationIntegrity(t, s)
}

func TestSchemaPendingVersionsAreAtomicAcrossErrorCancelAndPanic(t *testing.T) {
	for _, fault := range []string{"error", "cancel", "panic"} {
		t.Run(fault, func(t *testing.T) {
			raw, err := sqlite.Open(filepath.Join(t.TempDir(), "upgrade.db"))
			if err != nil {
				t.Fatal(err)
			}
			s := &Store{DB: raw}
			defer s.Close()
			if err := s.runSQLiteMigrations(context.Background(), []sqliteMigration{{version: 1, sql: baselineSchemaSQL}}); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			injected := errors.New("migration fixture failure")
			migrations := []sqliteMigration{{version: 1, sql: baselineSchemaSQL}, {version: 2, sql: "CREATE TABLE migration_two(id INTEGER)"}, {version: 3, sql: "CREATE TABLE migration_three(id INTEGER)", apply: func(context.Context, *sqlite.Tx) error {
				switch fault {
				case "cancel":
					cancel()
					return nil
				case "panic":
					panic(injected)
				default:
					return injected
				}
			}}}
			before := schemaDataSnapshot(t, s.DB)
			func() {
				defer func() {
					if fault == "panic" {
						if got := recover(); got != injected {
							t.Fatalf("panic=%v", got)
						}
					}
				}()
				err = s.runSQLiteMigrations(ctx, migrations)
			}()
			if fault == "error" && !errors.Is(err, injected) {
				t.Fatal(err)
			}
			if fault == "cancel" && !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			version, err := schemaVersion(context.Background(), s.DB)
			if err != nil || version != 1 || !reflect.DeepEqual(before, schemaDataSnapshot(t, s.DB)) {
				t.Fatalf("partial upgrade: version=%d err=%v", version, err)
			}
			assertMigrationIntegrity(t, s)
			migrations[2].apply = nil
			if err := s.runSQLiteMigrations(context.Background(), migrations); err != nil {
				t.Fatal("retry", err)
			}
			version, err = schemaVersion(context.Background(), s.DB)
			if err != nil || version != 3 {
				t.Fatalf("retry version=%d err=%v", version, err)
			}
		})
	}
}

func TestSchemaConcurrentAdoptionUsesIndependentConnections(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "concurrent.db")
	first, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if _, err := first.ExecContext(ctx, baselineSchemaSQL); err != nil {
		t.Fatal(err)
	}
	second, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	start, done := make(chan struct{}), make(chan error, 2)
	for _, raw := range []*sqlite.DB{first, second} {
		go func() { <-start; done <- (&Store{DB: raw}).Migrate(ctx) }()
	}
	close(start)
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	version, err := schemaVersion(ctx, first)
	if err != nil || version != SQLiteSchemaVersion {
		t.Fatalf("version=%d err=%v", version, err)
	}
	assertMigrationIntegrity(t, &Store{DB: first})
}

func TestSchemaAdoptionRejectsBrokenForeignKeysWithoutChangingData(t *testing.T) {
	raw, err := sqlite.Open(filepath.Join(t.TempDir(), "broken.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	ctx := context.Background()
	if _, err := raw.ExecContext(ctx, baselineSchemaSQL); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"PRAGMA foreign_keys=OFF", "INSERT INTO route_blocks(route_id,block_id) VALUES('missing-route','missing-block')", "PRAGMA foreign_keys=ON"} {
		if _, err := raw.ExecContext(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	assertRejectedSchemaUnchanged(t, &Store{DB: raw})
}
