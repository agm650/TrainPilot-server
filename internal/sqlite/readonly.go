package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"path/filepath"
)

func (d *DB) FilePath() string { return d.path }
func OpenReadOnly(ctx context.Context, path string) (*DB, error) {
	if path == ":memory:" {
		return nil, fmt.Errorf("separate read connection requires a file database")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	uri := (&url.URL{Scheme: "file", Path: absolute, RawQuery: "mode=ro&_pragma=busy_timeout(50)"}).String()
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return nil, classifyError(err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err = db.PingContext(ctx); err != nil {
		db.Close()
		return nil, classifyError(err)
	}
	return &DB{db: db, path: path}, nil
}
