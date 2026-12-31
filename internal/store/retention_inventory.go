package store

import (
	"context"
	"os"
	"path/filepath"

	"github.com/agm650/TrainPilot-server/internal/maintenance"
	"github.com/agm650/TrainPilot-server/internal/sqlite"
)

func (s *Store) RetentionInventory(ctx context.Context) (result maintenance.Inventory, err error) {
	result.Rows = map[string]int64{}
	result.Volumes = []maintenance.TableVolume{}
	db := s.DB
	path := db.FilePath()
	if path != "" && path != ":memory:" {
		reader, e := sqlite.OpenReadOnly(ctx, path)
		if e != nil {
			return result, e
		}
		defer reader.Close()
		db = reader
		var mode string
		if e := db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); e != nil {
			return result, e
		}
		if mode != "wal" {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, maintenance.BatchBudget)
			defer cancel()
		}
		for suffix, target := range map[string]*int64{"": &result.DatabaseBytes, "-wal": &result.WALBytes} {
			if info, e := os.Stat(path + suffix); e == nil {
				*target = info.Size()
			} else if !os.IsNotExist(e) {
				return result, e
			}
		}
		result.FreeBytes = maintenance.FreeSpace(filepath.Dir(path))
	}
	for _, table := range []string{"audit_events", "sessions", "control_leases"} {
		var n int64
		if e := db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&n); e != nil {
			return result, e
		}
		result.Rows[table] = n
	}
	rows, err := db.QueryContext(ctx, `SELECT d.name,coalesce(s.type,'table'),sum(d.pgsize) FROM dbstat d LEFT JOIN sqlite_schema s ON s.name=d.name GROUP BY d.name ORDER BY d.name LIMIT 256`)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var v maintenance.TableVolume
		if err := rows.Scan(&v.Name, &v.Kind, &v.Bytes); err != nil {
			return result, err
		}
		result.Volumes = append(result.Volumes, v)
		if v.Name == "audit_events" {
			result.AuditBytes = v.Bytes
		}
	}
	result.AuditReviewRequired = result.AuditBytes >= 100<<20
	return result, rows.Err()
}
