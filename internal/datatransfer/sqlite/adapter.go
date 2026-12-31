// Package sqlite implements the offline logical-record contract on SQLite.
package sqlite

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/agm650/TrainPilot-server/internal/config"
	"github.com/agm650/TrainPilot-server/internal/datatransfer"
	storesqlite "github.com/agm650/TrainPilot-server/internal/sqlite"
	"github.com/agm650/TrainPilot-server/internal/store"
)

type repository struct{ db *store.Store }

// Open is an explicit offline composition point. It may open its own marked
// staging database; production startup uses database.Open and refuses markers.
func Open(cfg config.DatabaseConfig) (datatransfer.Repository, error) {
	if err := cfg.ValidateBackend(); err != nil {
		return nil, err
	}
	mode := cfg.JournalMode
	if mode == "" {
		mode = "wal"
	}
	db, err := store.OpenWithJournalMode(cfg.Path, mode)
	if err != nil {
		return nil, err
	}
	return &repository{db: db}, nil
}
func (r *repository) Close() error { return r.db.Close() }
func quote(name string) string     { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }
func columns(names []string) string {
	result := make([]string, len(names))
	for i, name := range names {
		result[i] = quote(name)
	}
	return strings.Join(result, ",")
}

func (r *repository) Describe(ctx context.Context) (datatransfer.Manifest, error) {
	result := datatransfer.Manifest{}
	if err := r.db.DB.QueryRowContext(ctx, "PRAGMA user_version").Scan(&result.Version); err != nil {
		return result, err
	}
	rows, err := r.db.DB.QueryContext(ctx, `SELECT name FROM sqlite_schema WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		return result, err
	}
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return result, err
		}
		names = append(names, name)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return result, err
	}
	for _, name := range names {
		table := datatransfer.Table{Name: name}
		rows, err := r.db.DB.QueryContext(ctx, "PRAGMA table_info("+quote(name)+")")
		if err != nil {
			return result, err
		}
		keys := map[int]string{}
		for rows.Next() {
			var id, notNull, pk int
			var column, kind string
			var defaultValue any
			if err := rows.Scan(&id, &column, &kind, &notNull, &defaultValue, &pk); err != nil {
				rows.Close()
				return result, err
			}
			table.Columns = append(table.Columns, column)
			if pk > 0 {
				keys[pk] = column
			}
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return result, err
		}
		var positions []int
		for position := range keys {
			positions = append(positions, position)
		}
		sort.Ints(positions)
		for _, position := range positions {
			table.PrimaryKey = append(table.PrimaryKey, keys[position])
		}
		if len(table.PrimaryKey) == 0 {
			return result, errors.New("offline transfer requires explicit primary keys")
		}
		if err := r.db.DB.QueryRowContext(ctx, "SELECT count(*) FROM "+quote(name)).Scan(&table.Rows); err != nil {
			return result, err
		}
		result.Tables = append(result.Tables, table)
	}
	return result, nil
}

func (r *repository) CheckSafety(ctx context.Context) error {
	var leases, offs int
	if err := r.db.DB.QueryRowContext(ctx, `SELECT count(*) FROM control_leases WHERE state<>'released'`).Scan(&leases); err != nil {
		return err
	}
	if err := r.db.DB.QueryRowContext(ctx, `SELECT count(*) FROM lease_function_offs`).Scan(&offs); err != nil {
		return err
	}
	if leases != 0 || offs != 0 {
		return fmt.Errorf("offline transfer refused: unreleased leases=%d, pending function OFF=%d; satisfy STOP/OFF obligations first", leases, offs)
	}
	return r.integrity(ctx)
}

func (r *repository) ReadTable(ctx context.Context, table datatransfer.Table, consume func([]any) error) error {
	query := "SELECT " + columns(table.Columns) + " FROM " + quote(table.Name) + " ORDER BY " + columns(table.PrimaryKey)
	rows, err := r.db.DB.QueryContext(ctx, query)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		values := make([]any, len(table.Columns))
		dest := make([]any, len(values))
		for i := range values {
			dest[i] = &values[i]
		}
		if err := rows.Scan(dest...); err != nil {
			return err
		}
		if err := consume(values); err != nil {
			return err
		}
	}
	return rows.Err()
}

func compatible(source, target datatransfer.Manifest) bool {
	if source.Version != target.Version || len(source.Tables) != len(target.Tables) {
		return false
	}
	for i, table := range source.Tables {
		other := target.Tables[i]
		if table.Name != other.Name || !reflect.DeepEqual(table.Columns, other.Columns) || !reflect.DeepEqual(table.PrimaryKey, other.PrimaryKey) {
			return false
		}
	}
	return true
}

func (r *repository) ApplySnapshot(ctx context.Context, source datatransfer.Source, manifest datatransfer.Manifest, now time.Time) error {
	if err := source.CheckSafety(ctx); err != nil {
		return err
	}
	target, err := r.Describe(ctx)
	if err != nil {
		return err
	}
	if !compatible(manifest, target) {
		return errors.New("offline source and destination models are incompatible")
	}
	for _, table := range target.Tables {
		if table.Rows != 0 {
			return errors.New("offline destination database is not empty")
		}
	}
	return r.db.DB.WithTransaction(ctx, func(tx *storesqlite.Tx) error {
		// All tables are copied in one atomic unit. Defer FK checks until all
		// preserved identities and historical references have been inserted.
		if _, err := tx.ExecContext(ctx, "PRAGMA defer_foreign_keys=ON"); err != nil {
			return err
		}
		for _, table := range manifest.Tables {
			marks := strings.TrimSuffix(strings.Repeat("?,", len(table.Columns)), ",")
			query := "INSERT INTO " + quote(table.Name) + "(" + columns(table.Columns) + ") VALUES(" + marks + ")"
			if err := source.ReadTable(ctx, table, func(row []any) error {
				if len(row) != len(table.Columns) {
					return errors.New("offline row shape mismatch")
				}
				values, keep := datatransfer.RuntimeRecord(table, row, now)
				if !keep {
					return nil
				}
				_, err := tx.ExecContext(ctx, query, values...)
				return err
			}); err != nil {
				return fmt.Errorf("copy logical table %s: %w", table.Name, err)
			}
		}
		return nil
	})
}

func digest(ctx context.Context, source datatransfer.Source, table datatransfer.Table, now time.Time, transform bool) ([32]byte, int64, error) {
	hash := sha256.New()
	var count int64
	err := source.ReadTable(ctx, table, func(row []any) error {
		if transform {
			var keep bool
			row, keep = datatransfer.RuntimeRecord(table, row, now)
			if !keep {
				return nil
			}
		}
		if err := hashRecord(hash, row); err != nil {
			return err
		}
		count++
		return nil
	})
	var result [32]byte
	copy(result[:], hash.Sum(nil))
	return result, count, err
}

// Lengths and type tags preserve exact bytes, including invalid UTF-8 in
// historical records. JSON normalization must not hide a changed stored value.
func hashRecord(out io.Writer, row []any) error {
	write := func(value any) error { return binary.Write(out, binary.BigEndian, value) }
	if err := write(uint64(len(row))); err != nil {
		return err
	}
	for _, value := range row {
		var tag byte
		var data []byte
		switch v := value.(type) {
		case nil:
			tag = 0
		case int64:
			tag = 1
			data = make([]byte, 8)
			binary.BigEndian.PutUint64(data, uint64(v))
		case float64:
			tag = 2
			data = make([]byte, 8)
			binary.BigEndian.PutUint64(data, math.Float64bits(v))
		case string:
			tag = 3
			data = []byte(v)
		case []byte:
			tag = 4
			data = v
		default:
			return errors.New("unsupported offline record value type")
		}
		if err := write(tag); err != nil {
			return err
		}
		if err := write(uint64(len(data))); err != nil {
			return err
		}
		if _, err := out.Write(data); err != nil {
			return err
		}
	}
	return nil
}

func (r *repository) Verify(ctx context.Context, source datatransfer.Source, manifest datatransfer.Manifest, now time.Time) error {
	if err := r.integrity(ctx); err != nil {
		return err
	}
	actual, err := r.Describe(ctx)
	if err != nil {
		return err
	}
	if !compatible(manifest, actual) {
		return errors.New("destination model changed during transfer")
	}
	for _, table := range manifest.Tables {
		want, n, err := digest(ctx, source, table, now, true)
		if err != nil {
			return err
		}
		got, m, err := digest(ctx, r, table, now, false)
		if err != nil {
			return err
		}
		if want != got || n != m {
			return fmt.Errorf("destination logical data verification failed for %s", table.Name)
		}
	}
	return r.CheckSafety(ctx)
}

func (r *repository) integrity(ctx context.Context) error {
	var result string
	if err := r.db.DB.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return errors.New("offline database integrity check failed")
	}
	rows, err := r.db.DB.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return err
	}
	defer rows.Close()
	if rows.Next() {
		return errors.New("offline database has broken references")
	}
	return rows.Err()
}
