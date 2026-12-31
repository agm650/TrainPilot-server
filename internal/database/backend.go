// Package database selects the concrete adapter at composition boundaries.
package database

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/agm650/TrainPilot-server/internal/config"
	"github.com/agm650/TrainPilot-server/internal/store"
)

func IncompleteMarker(path string) string {
	if absolute, err := filepath.Abs(path); err == nil {
		path = absolute
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	} else if parent, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
		path = filepath.Join(parent, filepath.Base(path))
	}
	return path + ".transfer-incomplete"
}

func Validate(cfg config.DatabaseConfig) error {
	if err := cfg.ValidateBackend(); err != nil {
		return err
	}
	if _, err := os.Lstat(IncompleteMarker(cfg.Path)); err == nil {
		return errors.New("incomplete database transfer; keep the source backup and finish or discard the staging destination")
	} else if !os.IsNotExist(err) {
		return err
	}
	return nil
}

// Open validates the selector before opening a file or running migrations.
// SQLite is the sole implemented backend; an unknown name never falls back.
func Open(cfg config.DatabaseConfig) (*store.Store, error) {
	if err := Validate(cfg); err != nil {
		return nil, err
	}
	mode := cfg.JournalMode
	if mode == "" {
		mode = "wal"
	}
	return store.OpenWithJournalMode(cfg.Path, mode)
}
