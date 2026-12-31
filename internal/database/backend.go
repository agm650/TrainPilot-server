// Package database selects the concrete adapter at composition boundaries.
package database

import (
	"github.com/agm650/TrainPilot-server/internal/config"
	"github.com/agm650/TrainPilot-server/internal/store"
)

// Open validates the selector before opening a file or running migrations.
// SQLite is the sole implemented backend; an unknown name never falls back.
func Open(cfg config.DatabaseConfig) (*store.Store, error) {
	if err := cfg.ValidateBackend(); err != nil {
		return nil, err
	}
	mode := cfg.JournalMode
	if mode == "" {
		mode = "wal"
	}
	return store.OpenWithJournalMode(cfg.Path, mode)
}
