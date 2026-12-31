package database

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agm650/TrainPilot-server/internal/config"
	"github.com/agm650/TrainPilot-server/internal/store"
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

func TestIncompleteTransferIsRefusedIncludingThroughSymlink(t *testing.T) {
	path := filepath.Join(t.TempDir(), "incomplete.db")
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(IncompleteMarker(path), []byte("incomplete"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(filepath.Dir(path), "alias.db")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	for _, candidate := range []string{path, link} {
		if db, err := Open(config.DatabaseConfig{Backend: "sqlite", Path: candidate}); err == nil || db != nil || !strings.Contains(err.Error(), "incomplete database transfer") {
			t.Fatal("incomplete target opened", err)
		}
	}
}
