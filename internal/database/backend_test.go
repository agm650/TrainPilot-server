package database

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/agm650/TrainPilot-server/internal/config"
)

func TestUnsupportedBackendNeverCreatesLocalDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "must-not-exist.db")
	if db, err := Open(config.DatabaseConfig{Backend: "postgresql", Path: path}); err == nil || db != nil {
		t.Fatal(db, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("unknown backend created a SQLite file", err)
	}
}
