package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/config"
	"github.com/agm650/TrainPilot-server/internal/store"
)

func TestManagedPrePurgeBackupsRetainSevenDaysAndIgnoreOtherFiles(t *testing.T) {
	ctx := context.Background()
	cfg := config.Default()
	cfg.Database.Path = filepath.Join(t.TempDir(), "source.db")
	cfg.Maintenance.BackupDirectory = filepath.Join(t.TempDir(), "backups")
	db, err := store.Open(cfg.Database.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m := NewManaged(cfg, "")
	old := time.Date(2026, 12, 1, 1, 0, 0, 0, time.UTC)
	first, err := m.BeforePurge(ctx, old)
	if err != nil {
		t.Fatal(err)
	}
	manual := filepath.Join(m.Directory(), "operator-backup.tar.gz")
	if err := os.WriteFile(manual, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(m.Directory(), "pre-purge-20000101T010000.000000000Z-ABCDEFGHIJKLMNOPQRSTUVWXYZ.tar.gz")
	if err := os.Symlink(manual, link); err != nil {
		t.Fatal(err)
	}
	second, err := m.BeforePurge(ctx, old.Add(8*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(first); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("expired automatic backup retained", err)
	}
	for _, path := range []string{second, manual, link} {
		if _, err := os.Lstat(path); err != nil {
			t.Fatal("unrelated or current file removed", path, err)
		}
	}
	info, err := os.Stat(second)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal(info, err)
	}
	// The namespace must be owned; never adopt an existing operator directory.
	cfg.Maintenance.BackupDirectory = t.TempDir()
	if _, err := NewManaged(cfg, "").BeforePurge(ctx, old); err == nil {
		t.Fatal("unowned directory adopted")
	}
}
func TestOnlineBackupRejectsForeignKeyCorruptionWithoutPublishing(t *testing.T) {
	ctx := context.Background()
	cfg := config.Default()
	cfg.Database.Path = filepath.Join(t.TempDir(), "source.db")
	db, err := store.Open(cfg.Database.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.DB.ExecContext(ctx, `PRAGMA foreign_keys=OFF; INSERT INTO lease_function_offs(lease_id,address,number) VALUES('missing',3,2); PRAGMA foreign_keys=ON`); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "bad.tar.gz")
	if err := CreateOnline(ctx, cfg, "", output); err == nil || !strings.Contains(err.Error(), "foreign key") {
		t.Fatal(err)
	}
	if _, err := os.Stat(output); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("invalid backup published", err)
	}
}
