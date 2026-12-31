package backup

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/agm650/TrainPilot-server/internal/config"
	"github.com/agm650/TrainPilot-server/internal/maintenance"
)

// CreateOnline uses SQLite's backup API, never a copy of live DB/WAL files.
// A complete restore verifies archive checksums, SQLite integrity and FKs before
// maintenance receives success and can start deleting application data.
func CreateOnline(ctx context.Context, cfg config.Config, configPath, output string) (err error) {
	if err = cfg.Database.ValidateBackend(); err != nil {
		return err
	}
	work, err := os.MkdirTemp(filepath.Dir(output), ".pre-purge-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	snapshot := filepath.Join(work, "database.db")
	if err = snapshotSQLite(ctx, cfg.Database.Path, snapshot); err != nil {
		return err
	}
	var configBytes []byte
	if configPath != "" {
		configBytes, err = os.ReadFile(configPath)
	} else {
		configBytes, err = json.Marshal(cfg)
	}
	if err != nil {
		return err
	}
	files := map[string]string{"database.db": snapshot}
	if cfg.HTTP.TLSCert != "" {
		files["tls.crt"] = cfg.HTTP.TLSCert
	}
	if cfg.HTTP.TLSKey != "" {
		files["tls.key"] = cfg.HTTP.TLSKey
	}
	archive := filepath.Join(work, "snapshot.tar.gz")
	if err = writeSnapshotArchive(ctx, cfg, configBytes, files, archive); err != nil {
		return err
	}
	restored := filepath.Join(work, "verified")
	if err = RestoreContext(ctx, archive, restored); err != nil {
		return err
	}
	if err = checkSQLiteOperational(ctx, filepath.Join(restored, "database.db"), cfg.Database.JournalMode); err != nil {
		return err
	}
	// Publish only the already verified archive, without overwriting an existing file.
	return os.Link(archive, output)
}

type Managed struct {
	cfg                   config.Config
	configPath, directory string
}

func NewManaged(cfg config.Config, configPath string) *Managed {
	directory := cfg.Maintenance.BackupDirectory
	if directory == "" {
		directory = cfg.Database.Path + ".maintenance-backups"
	}
	return &Managed{cfg: cfg, configPath: configPath, directory: directory}
}
func (m *Managed) Directory() string { return m.directory }

// The private directory marker binds generated backups to their database.
// No unrelated files, symlinks or ordinary operator backups are pruned.
func (m *Managed) prepare() error {
	absolute, err := filepath.Abs(m.directory)
	if err != nil {
		return err
	}
	database, err := filepath.Abs(m.cfg.Database.Path)
	if err != nil {
		return err
	}
	if absolute == database || absolute == filepath.Dir(database) {
		return errors.New("maintenance backups require a dedicated directory")
	}
	info, err := os.Lstat(absolute)
	if os.IsNotExist(err) {
		if err = os.MkdirAll(filepath.Dir(absolute), 0o700); err != nil {
			return err
		}
		if err = os.Mkdir(absolute, 0o700); err != nil {
			return err
		}
		// Ownership is established only for a newly created directory.
		if err = os.WriteFile(filepath.Join(absolute, ".trainpilot-maintenance"), []byte(database+"\n"), 0o600); err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("maintenance backup directory must not be a symlink")
	}
	marker := filepath.Join(absolute, ".trainpilot-maintenance")
	metadata, err := os.Lstat(marker)
	if err != nil || !metadata.Mode().IsRegular() {
		return errors.New("maintenance backup directory is not owned by this installation")
	}
	data, err := os.ReadFile(marker)
	if err != nil {
		return err
	}
	if string(data) != database+"\n" {
		return errors.New("maintenance backup directory belongs to another database")
	}
	return nil
}

// BeforePurge retains seven days by default, pruning only after a new verified
// backup exists. A failed backup or failed cleanup aborts this purge invocation.
func (m *Managed) BeforePurge(ctx context.Context, now time.Time) (string, error) {
	if m.cfg.Database.Path == ":memory:" {
		return "", errors.New("pre-purge backup requires a disk database")
	}
	if err := m.prepare(); err != nil {
		return "", err
	}
	name := "pre-purge-" + now.UTC().Format("20060102T150405.000000000Z") + "-" + rand.Text() + ".tar.gz"
	output := filepath.Join(m.directory, name)
	if err := CreateOnline(ctx, m.cfg, m.configPath, output); err != nil {
		return "", err
	}
	// Parse the configured day syntax without introducing a second duration parser.
	retention, err := maintenance.ParseDuration(m.cfg.Maintenance.BackupRetention)
	if err != nil {
		return "", err
	}
	entries, err := os.ReadDir(m.directory)
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		file := entry.Name()
		if !strings.HasPrefix(file, "pre-purge-") || !strings.HasSuffix(file, ".tar.gz") {
			continue
		}
		stamp := strings.TrimSuffix(strings.TrimPrefix(file, "pre-purge-"), ".tar.gz")
		parts := strings.Split(stamp, "-")
		if len(parts) != 2 || len(parts[1]) != 26 {
			continue
		}
		at, e := time.Parse("20060102T150405.000000000Z", parts[0])
		if e != nil || !at.Before(now.Add(-retention)) {
			continue
		}
		metadata, e := entry.Info()
		if e != nil {
			return "", e
		}
		if !metadata.Mode().IsRegular() {
			continue
		}
		// Symlink entries are not regular and are never followed.
		if e = os.Remove(filepath.Join(m.directory, file)); e != nil {
			return "", fmt.Errorf("prune pre-purge backup: %w", e)
		}
	}
	return output, nil
}
