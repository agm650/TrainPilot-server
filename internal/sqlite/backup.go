package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	driver "modernc.org/sqlite"
)

// SnapshotFile uses a separate read connection, leaving the command pool free.
// WAL readers keep a stable snapshot while ordinary writes continue. Other
// journal modes use SQLite's incremental backup restart semantics instead.
func SnapshotFile(ctx context.Context, source, destination string) (err error) {
	defer func() { err = classifyError(err) }()
	if source == ":memory:" {
		return fmt.Errorf("online backup requires a disk database")
	}
	absolute, err := filepath.Abs(source)
	if err != nil {
		return err
	}
	destination, err = filepath.Abs(destination)
	if err != nil {
		return err
	}
	if absolute == destination {
		return fmt.Errorf("backup source and destination must differ")
	}
	file, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	if err = file.Close(); err != nil {
		os.Remove(destination)
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(destination)
		}
	}()
	uri := (&url.URL{Scheme: "file", Path: absolute, RawQuery: "mode=ro&_pragma=busy_timeout(50)"}).String()
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	var mode string
	if err = conn.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil {
		return err
	}
	if mode == "wal" {
		if _, err = conn.ExecContext(ctx, "BEGIN"); err != nil {
			return err
		}
		defer conn.ExecContext(context.Background(), "ROLLBACK")
		var n int
		if err = conn.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema").Scan(&n); err != nil {
			return err
		}
	}
	return conn.Raw(func(raw any) (backupErr error) {
		opener, ok := raw.(interface {
			NewBackup(string) (*driver.Backup, error)
		})
		if !ok {
			return fmt.Errorf("SQLite online backup unsupported")
		}
		target := (&url.URL{Scheme: "file", Path: destination}).String()
		b, e := opener.NewBackup(target)
		if e != nil {
			return e
		}
		defer func() { backupErr = errors.Join(backupErr, b.Finish()) }()
		for {
			if e = ctx.Err(); e != nil {
				return e
			}
			more, stepErr := b.Step(8)
			if stepErr != nil {
				var sqliteErr *driver.Error
				if !errors.As(stepErr, &sqliteErr) || (sqliteErr.Code()&255 != 5 && sqliteErr.Code()&255 != 6) {
					return stepErr
				}
			} else if !more {
				return nil
			}
			if stepErr != nil || mode != "wal" {
				timer := time.NewTimer(time.Millisecond)
				select {
				case <-timer.C:
				case <-ctx.Done():
					timer.Stop()
					return ctx.Err()
				}
			}
		}
	})
}
