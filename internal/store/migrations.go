package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/agm650/TrainPilot-server/internal/sqlite"
)

// SQLite version is independent of application, HTTP and archive versions.
const SQLiteSchemaVersion = 2
const baselineSchemaFingerprint = "7e4ba17eb73715d1b2399ada8511f679b52f4fa77edfdad4a2e2b1a36eeff2a0"
const retentionSchemaFingerprint = "68db4afdf2b19b7163e1869ae794dcc56d94e5386ed9006ee789ab9aa2904f49"

//go:embed migrations/001_baseline.sql
var baselineSchemaSQL string

//go:embed migrations/002_retention.sql
var retentionSchemaSQL string

var ErrUnsupportedSchema = errors.New("unsupported SQLite schema")
var ErrFutureSchema = errors.New("SQLite schema is newer than this binary")

type sqliteMigration struct {
	version int
	name    string
	sql     string
	apply   func(context.Context, *sqlite.Tx) error
}

func (s *Store) Migrate(ctx context.Context) (err error) {
	started := time.Now()
	defer func() { s.observe(ctx, "migrate", started, err) }()
	return s.runSQLiteMigrations(ctx, []sqliteMigration{{version: 1, name: "application 1.2.0 baseline", sql: baselineSchemaSQL}, {version: 2, name: "retention timestamps and indexes", sql: retentionSchemaSQL, apply: func(ctx context.Context, tx *sqlite.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE control_leases SET released_at=? WHERE state='released' AND released_at IS NULL`, timeText(time.Now().UTC()))
		return err
	}}})
}

type migrationReader interface {
	QueryContext(context.Context, string, ...any) (*sqlite.Rows, error)
}

func schemaVersion(ctx context.Context, reader migrationReader) (int, error) {
	rows, err := reader.QueryContext(ctx, "PRAGMA user_version")
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, fmt.Errorf("read schema version: %w", errors.Join(sql.ErrNoRows, rows.Err()))
	}
	var version int
	if err := rows.Scan(&version); err != nil {
		return 0, err
	}
	return version, rows.Err()
}

func schemaFingerprint(ctx context.Context, reader migrationReader) (string, int, error) {
	rows, err := reader.QueryContext(ctx, `SELECT type,name,tbl_name,sql FROM sqlite_schema WHERE sql IS NOT NULL AND name NOT LIKE 'sqlite_%' ORDER BY CASE type WHEN 'table' THEN 0 WHEN 'index' THEN 1 ELSE 2 END,name`)
	if err != nil {
		return "", 0, err
	}
	defer rows.Close()
	var objects []string
	for rows.Next() {
		var kind, name, table, ddl string
		if err := rows.Scan(&kind, &name, &table, &ddl); err != nil {
			return "", 0, err
		}
		objects = append(objects, kind+"\x00"+name+"\x00"+table+"\x00"+strings.Join(strings.Fields(ddl), " "))
	}
	if err := rows.Err(); err != nil {
		return "", 0, err
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(objects, "\n")))), len(objects), nil
}

func unsupportedSchema(detail string) error {
	return fmt.Errorf("%w: %s; keep an offline backup and export archives with the previous binary, or restore the supported application 1.2.0 baseline; see docs/SQLITE_MIGRATIONS.md", ErrUnsupportedSchema, detail)
}

func checkSchemaVersion(version, latest int) error {
	if version > latest {
		return fmt.Errorf("%w: database=%d binary=%d; use a compatible binary or restore its matching offline backup", ErrFutureSchema, version, latest)
	}
	if version < 0 {
		return unsupportedSchema(fmt.Sprintf("negative user_version %d", version))
	}
	return nil
}

func validateBaselineSchema(ctx context.Context, reader migrationReader) (bool, error) {
	fingerprint, count, err := schemaFingerprint(ctx, reader)
	if err != nil {
		return false, err
	}
	if count == 0 {
		return true, nil
	}
	if fingerprint != baselineSchemaFingerprint {
		return false, unsupportedSchema("unrecognized or modified baseline")
	}
	return false, nil
}

func validateRetentionSchema(ctx context.Context, reader migrationReader) error {
	fingerprint, _, err := schemaFingerprint(ctx, reader)
	if err != nil {
		return err
	}
	if fingerprint != retentionSchemaFingerprint {
		return unsupportedSchema("unrecognized or modified retention schema")
	}
	return nil
}

func migrationIntegrity(ctx context.Context, tx *sqlite.Tx) error {
	rows, err := tx.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return err
	}
	violated := rows.Next()
	readErr := rows.Err()
	closeErr := rows.Close()
	if violated {
		return unsupportedSchema("foreign key violations before adoption")
	}
	return errors.Join(readErr, closeErr)
}

func (s *Store) runSQLiteMigrations(ctx context.Context, migrations []sqliteMigration) error {
	for i, migration := range migrations {
		if migration.version != i+1 {
			return errors.New("SQLite migrations must be contiguous and ordered from version 1")
		}
	}
	if len(migrations) == 0 {
		return errors.New("SQLite migration catalog is empty")
	}
	version, err := schemaVersion(ctx, s.DB)
	if err != nil {
		return err
	}
	if err := checkSchemaVersion(version, len(migrations)); err != nil {
		return err
	}
	if version == len(migrations) {
		if version == 2 {
			return validateRetentionSchema(ctx, s.DB)
		}
		// Reopening executes reads only. A missing table is not repaired silently.
		if version == 1 {
			empty, err := validateBaselineSchema(ctx, s.DB)
			if err != nil {
				return err
			}
			if empty {
				return unsupportedSchema("version 1 has no schema")
			}
		}
		return nil
	}
	return s.DB.WithTransaction(ctx, func(tx *sqlite.Tx) error {
		// Another connection may have completed adoption while BEGIN waited.
		version, err := schemaVersion(ctx, tx)
		if err != nil {
			return err
		}
		if err := checkSchemaVersion(version, len(migrations)); err != nil {
			return err
		}
		if version == 1 {
			empty, e := validateBaselineSchema(ctx, tx)
			if e != nil {
				return e
			}
			if empty {
				return unsupportedSchema("version 1 has no schema")
			}
		}
		if version == 2 {
			if err := validateRetentionSchema(ctx, tx); err != nil {
				return err
			}
		}
		adopt := false
		if version == 0 {
			empty, err := validateBaselineSchema(ctx, tx)
			if err != nil {
				return err
			}
			adopt = !empty
			if adopt {
				if err := migrationIntegrity(ctx, tx); err != nil {
					return err
				}
			}
		}
		for _, migration := range migrations[version:] {
			if !(adopt && migration.version == 1) {
				if migration.sql != "" {
					if _, err := tx.ExecContext(ctx, migration.sql); err != nil {
						return fmt.Errorf("SQLite migration %d (%s): %w", migration.version, migration.name, err)
					}
				}
				if migration.apply != nil {
					if err := migration.apply(ctx, tx); err != nil {
						return fmt.Errorf("SQLite migration %d (%s): %w", migration.version, migration.name, err)
					}
				}
			}
			if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version=%d", migration.version)); err != nil {
				return err
			}
		}
		return migrationIntegrity(ctx, tx)
	})
}
