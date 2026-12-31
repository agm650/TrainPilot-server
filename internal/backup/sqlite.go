package backup

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"time"

	"github.com/agm650/TrainPilot-server/internal/sqlite"
	"github.com/agm650/TrainPilot-server/internal/store"
	_ "modernc.org/sqlite"
)

func snapshotSQLite(ctx context.Context, source, destination string) error {
	return sqlite.SnapshotFile(ctx, source, destination)
}

func checkSQLiteOperational(ctx context.Context, path, mode string) error {
	db, err := store.OpenWithJournalMode(path, mode)
	if err != nil {
		return err
	}
	defer db.Close()
	return db.CheckReady(ctx)
}

// The public backup manifest remains the existing SQLite format.
func checkSQLiteSnapshot(parent context.Context, path string) error {
	// Check the restored copy only. Never migrate or rewrite the source database.
	uri := (&url.URL{Scheme: "file", Path: path, RawQuery: "mode=rw"}).String()
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	var integrity string
	checkErr := db.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&integrity)
	if checkErr == nil && integrity == "ok" {
		rows, e := db.QueryContext(ctx, "PRAGMA foreign_key_check")
		if e != nil {
			checkErr = e
		} else {
			if rows.Next() {
				checkErr = fmt.Errorf("SQLite foreign key check failed")
			}
			if e = rows.Err(); e != nil {
				checkErr = e
			}
			if e = rows.Close(); checkErr == nil {
				checkErr = e
			}
		}
	}
	closeErr := db.Close()
	if checkErr != nil {
		return checkErr
	}
	if closeErr != nil {
		return closeErr
	}
	if integrity != "ok" {
		return fmt.Errorf("SQLite integrity check failed: %s", integrity)
	}
	return nil
}
