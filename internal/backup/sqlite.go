package backup

import (
	"context"
	"database/sql"
	"fmt"
	_ "modernc.org/sqlite"
	"net/url"
	"time"
)

// The public backup manifest remains the existing SQLite format.
func checkSQLiteSnapshot(path string) error {
	// Check the restored copy only. Never migrate or rewrite the source database.
	uri := (&url.URL{Scheme: "file", Path: path, RawQuery: "mode=rw"}).String()
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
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
