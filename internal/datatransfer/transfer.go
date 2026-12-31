// Package datatransfer coordinates a locked, offline replacement installation.
// It streams internal logical records; it defines no new public archive format.
package datatransfer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/agm650/TrainPilot-server/internal/backup"
	"github.com/agm650/TrainPilot-server/internal/config"
	"github.com/agm650/TrainPilot-server/internal/database"
	"github.com/agm650/TrainPilot-server/internal/instance"
)

type Table struct {
	Name                string
	Columns, PrimaryKey []string
	Rows                int64
}
type Manifest struct {
	Version int
	Tables  []Table
}
type Source interface {
	Describe(context.Context) (Manifest, error)
	CheckSafety(context.Context) error
	ReadTable(context.Context, Table, func([]any) error) error
}
type Repository interface {
	Source
	ApplySnapshot(context.Context, Source, Manifest, time.Time) error
	Verify(context.Context, Source, Manifest, time.Time) error
	Close() error
}
type Open func(config.DatabaseConfig) (Repository, error)
type Options struct {
	ConfigPath, Destination string
	DryRun                  bool
}
type Report struct {
	DryRun             bool             `json:"dryRun"`
	Tables             map[string]int64 `json:"tables"`
	SessionsRevoked    bool             `json:"sessionsRevoked"`
	RuntimeInvalidated bool             `json:"runtimeInvalidated"`
}

// RuntimeRecord applies the approved replacement policy without altering IDs,
// credentials, audit or released lease history. Input rows are never mutated.
func RuntimeRecord(table Table, row []any, now time.Time) ([]any, bool) {
	if table.Name == "readiness_probe" {
		return nil, false
	}
	result := append([]any(nil), row...)
	set := func(name string, value any) {
		for i, column := range table.Columns {
			if column == name {
				result[i] = value
				return
			}
		}
	}
	switch table.Name {
	case "sessions":
		for i, column := range table.Columns {
			if column == "revoked_at" && result[i] == nil {
				result[i] = now.UTC().Format(time.RFC3339Nano)
			}
		}
	case "routes":
		set("state", "idle")
		set("reserved_by_session", "")
	case "blocks":
		set("occupied", int64(0))
	case "turnouts":
		set("desired_position", "")
		set("reported_position", "")
		set("desired_state", "unknown")
		set("reported_state", "unknown")
		set("pending", int64(0))
		set("reported_status", "unknown")
		set("quality", "")
		set("command_status", "idle")
	}
	return result, true
}

func emptyDestination(path string) error {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("transfer destination must be an empty directory or absent")
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return err
	}
	if len(entries) != 0 {
		return errors.New("transfer destination is not empty")
	}
	return nil
}

func Run(ctx context.Context, options Options, open Open) (report Report, err error) {
	if err := ctx.Err(); err != nil {
		return report, err
	}
	if open == nil {
		return report, errors.New("offline transfer requires an adapter")
	}
	if options.ConfigPath == "" || options.Destination == "" {
		return report, errors.New("source config and destination are required")
	}
	cfg, err := config.Load(options.ConfigPath)
	if err != nil {
		return report, err
	}
	if err := database.Validate(cfg.Database); err != nil {
		return report, err
	}
	destination, err := filepath.Abs(options.Destination)
	if err != nil {
		return report, err
	}
	if err := emptyDestination(destination); err != nil {
		return report, err
	}
	// This separate path locks the destination before it exists. Locks never
	// wait, so opposed maintenance operations fail rather than deadlocking.
	release, err := instance.Lock(destination)
	if err != nil {
		return report, err
	}
	defer release()
	if err := emptyDestination(destination); err != nil {
		return report, err
	}
	report = Report{DryRun: options.DryRun, Tables: map[string]int64{}}
	err = backup.WithOfflineSnapshot(ctx, options.ConfigPath, func(archive string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		work, err := os.MkdirTemp("", "trainpilot-source-*")
		if err != nil {
			return err
		}
		defer os.RemoveAll(work)
		snapshot := filepath.Join(work, "snapshot")
		if err := backup.RestoreContext(ctx, archive, snapshot); err != nil {
			return err
		}
		sourceConfig := cfg.Database
		sourceConfig.Path = filepath.Join(snapshot, "database.db")
		source, err := open(sourceConfig)
		if err != nil {
			return err
		}
		defer source.Close()
		if err := source.CheckSafety(ctx); err != nil {
			return err
		}
		manifest, err := source.Describe(ctx)
		if err != nil {
			return err
		}
		for _, table := range manifest.Tables {
			count := table.Rows
			if table.Name == "readiness_probe" {
				count = 0
			}
			report.Tables[table.Name] = count
		}
		parent := filepath.Dir(destination)
		if options.DryRun {
			parent = ""
		}
		stage, err := os.MkdirTemp(parent, ".trainpilot-transfer-*")
		if err != nil {
			return err
		}
		defer os.RemoveAll(stage)
		path := filepath.Join(stage, "database.db")
		marker := database.IncompleteMarker(path)
		if err := os.WriteFile(marker, []byte("incomplete offline transfer\n"), 0o600); err != nil {
			return err
		}
		targetConfig := cfg.Database
		targetConfig.Path = path
		// The offline adapter alone may open its own marked staging database.
		target, err := open(targetConfig)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		applyErr := target.ApplySnapshot(ctx, source, manifest, now)
		if applyErr == nil {
			applyErr = target.Verify(ctx, source, manifest, now)
		}
		applyErr = errors.Join(applyErr, target.Close())
		if applyErr != nil {
			return applyErr
		}
		if err := os.Chmod(path, 0o600); err != nil {
			return err
		}
		if err := writeConfiguration(cfg, snapshot, stage, destination); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := os.Remove(marker); err != nil {
			return err
		}
		if !options.DryRun {
			if err := emptyDestination(destination); err != nil {
				return err
			}
			if _, err := os.Lstat(destination); err == nil {
				if err := os.Remove(destination); err != nil {
					return err
				}
			}
			if err := os.Rename(stage, destination); err != nil {
				return err
			}
		}
		report.SessionsRevoked = true
		report.RuntimeInvalidated = true
		return nil
	})
	return report, err
}

func writeConfiguration(cfg config.Config, snapshot, stage, destination string) error {
	cfg.Database.Path = filepath.Join(destination, "database.db")
	cfg.Maintenance.BackupDirectory = filepath.Join(destination, "maintenance-backups")
	cfg.SeedDemo = false
	// This replaces the same installation. Keep its central identity and server
	// settings; relocate only files that are copied into the destination.
	for _, item := range []struct {
		name string
		path *string
	}{{"tls.crt", &cfg.HTTP.TLSCert}, {"tls.key", &cfg.HTTP.TLSKey}} {
		if *item.path == "" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(snapshot, item.name))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(stage, item.name), data, 0o600); err != nil {
			return err
		}
		*item.path = filepath.Join(destination, item.name)
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(stage, "config.json"), append(data, '\n'), 0o600); err != nil {
		return fmt.Errorf("write destination configuration: %w", err)
	}
	return nil
}
