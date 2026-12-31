package backup

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"time"

	_ "modernc.org/sqlite"
)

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
