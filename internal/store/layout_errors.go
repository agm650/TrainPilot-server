package store

import (
	"errors"

	"github.com/agm650/TrainPilot-server/internal/persistence/faults"
	driver "modernc.org/sqlite"
	"modernc.org/sqlite/lib"
)

// SQLite constraint recognition belongs to the adapter. Archive consumers see
// the same diagnostic text without importing the SQL driver or its codes.
func classifyLayoutError(err error) error {
	var sqliteErr *driver.Error
	if errors.As(err, &sqliteErr) && sqliteErr.Code()&0xff == sqlite3.SQLITE_CONSTRAINT {
		return faults.Classify(err, faults.ErrConstraint)
	}
	return err
}
