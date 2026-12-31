package maintenance_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/backup"
	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/config"
	"github.com/agm650/TrainPilot-server/internal/coordination"
	"github.com/agm650/TrainPilot-server/internal/maintenance"
	"github.com/agm650/TrainPilot-server/internal/store"
)

// A production deadline is a supported result, including under race/slow VMs.
// A new test invocation requires validation and a new connection, never an
// automatic replay of an uncertain batch inside the production operation.
func reopenRetentionFixture(t *testing.T, db *store.Store, path string) *store.Store {
	t.Helper()
	ctx := context.Background()
	var integrity string
	if err := db.DB.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatal(integrity, err)
	}
	rows, err := db.DB.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	violation, rowsErr := rows.Next(), rows.Err()
	closeErr := rows.Close()
	if violation || rowsErr != nil || closeErr != nil {
		t.Fatal("foreign key violation", violation, rowsErr, closeErr)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := reopened.CheckReady(ctx); err != nil {
		reopened.Close()
		t.Fatal(err)
	}
	return reopened
}

func runRetentionFixture(t *testing.T, cfg *config.Config, db **store.Store, now time.Time, request maintenance.Request) (maintenance.Report, map[string]int, string) {
	t.Helper()
	deleted := map[string]int{}
	firstBackup := ""
	for attempt := 0; attempt < 6; attempt++ {
		svc, err := maintenance.New(cfg.Maintenance, *db, coordination.NewSessionReferences(), backup.NewManaged(*cfg, ""), clock.NewFake(now), time.UTC, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		report, err := svc.Run(context.Background(), request)
		for kind, result := range report.Results {
			deleted[kind] += result.Deleted
		}
		if firstBackup == "" {
			firstBackup = report.Backup
		}
		if err == nil {
			return report, deleted, firstBackup
		}
		if !errors.Is(err, context.DeadlineExceeded) || report.Complete {
			t.Fatal(report, err)
		}
		t.Logf("validating explicit fixture recovery after bounded operation: %v", err)
		*db = reopenRetentionFixture(t, *db, cfg.Database.Path)
		cfg.Maintenance.BatchSize = max(1, cfg.Maintenance.BatchSize/2)
	}
	t.Fatal("bounded fixture recovery exhausted")
	return maintenance.Report{}, nil, ""
}
