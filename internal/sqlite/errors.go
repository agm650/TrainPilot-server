package sqlite

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"

	"github.com/agm650/TrainPilot-server/internal/persistence/faults"
	sqliteDriver "modernc.org/sqlite"
	sqliteLib "modernc.org/sqlite/lib"
)

func classifyError(err error) error {
	if err == nil || errors.Is(err, context.Canceled) {
		return err
	}
	if errors.Is(err, sql.ErrNoRows) {
		return faults.Classify(err, faults.ErrNotFound)
	}
	if errors.Is(err, sql.ErrConnDone) || errors.Is(err, driver.ErrBadConn) || errors.Is(err, context.DeadlineExceeded) {
		return faults.Classify(err, faults.ErrUnavailable)
	}
	var cause *sqliteDriver.Error
	if errors.As(err, &cause) {
		switch cause.Code() & 0xff {
		case sqliteLib.SQLITE_CONSTRAINT:
			return faults.Classify(err, faults.ErrConstraint)
		case sqliteLib.SQLITE_BUSY, sqliteLib.SQLITE_LOCKED, sqliteLib.SQLITE_READONLY, sqliteLib.SQLITE_IOERR, sqliteLib.SQLITE_CORRUPT, sqliteLib.SQLITE_FULL, sqliteLib.SQLITE_CANTOPEN, sqliteLib.SQLITE_PROTOCOL, sqliteLib.SQLITE_NOTADB:
			return faults.Classify(err, faults.ErrUnavailable)
		}
	}
	return err
}

func (d *DB) classify(err error) error {
	if err != nil && d.closed.Load() {
		return faults.Classify(err, faults.ErrUnavailable)
	}
	return classifyError(err)
}

// Row and Rows retain database/sql's scanning behavior while classifying
// deferred driver errors at the adapter boundary.
type Row struct {
	*sql.Row
	classify func(error) error
}

func (r *Row) Scan(dest ...any) error { return r.classify(r.Row.Scan(dest...)) }
func (r *Row) Err() error             { return r.classify(r.Row.Err()) }

type Rows struct {
	*sql.Rows
	classify func(error) error
}

func (r *Rows) Scan(dest ...any) error { return r.classify(r.Rows.Scan(dest...)) }
func (r *Rows) Err() error             { return r.classify(r.Rows.Err()) }
func (r *Rows) Close() error           { return r.classify(r.Rows.Close()) }
