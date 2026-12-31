package sqlite

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSnapshotFileUsesIndependentConnectionAndPreservesSource(t *testing.T) {
	ctx := context.Background()
	source := filepath.Join(t.TempDir(), "source.db")
	db, err := Open(source)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, `CREATE TABLE sample(id INTEGER PRIMARY KEY,value TEXT); INSERT INTO sample VALUES(1,'source')`); err != nil {
		t.Fatal(err)
	}
	// Exhaust the ordinary single-connection pool while the backup is taken.
	held, err := db.db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	target := filepath.Join(t.TempDir(), "snapshot.db")
	bounded, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := SnapshotFile(bounded, source, target); err != nil {
		t.Fatal(err)
	}
	reader, err := OpenReadOnly(ctx, target)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	var value string
	if err := reader.QueryRowContext(ctx, "SELECT value FROM sample WHERE id=1").Scan(&value); err != nil || value != "source" {
		t.Fatal(value, err)
	}
	info, err := os.Stat(target)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal(info, err)
	}
	if err := SnapshotFile(ctx, source, target); !errors.Is(err, os.ErrExist) {
		t.Fatal("overwrote backup", err)
	}
	if err := SnapshotFile(ctx, source, source); err == nil {
		t.Fatal("same-file backup admitted")
	}
	cancelled, end := context.WithCancel(ctx)
	end()
	partial := filepath.Join(t.TempDir(), "cancelled.db")
	if err := SnapshotFile(cancelled, source, partial); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := os.Stat(partial); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("partial file retained", err)
	}
}
