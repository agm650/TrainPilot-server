package sqlite

import (
	"context"
	"database/sql"
	sqldriver "database/sql/driver"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/agm650/TrainPilot-server/internal/persistence/faults"
	driver "modernc.org/sqlite"
)

// Chronological ordering for persisted RFC3339 values, including historical
// variable fractions and offsets. Invalid values sort before valid instants:
// they cannot renew a lease, and scanning a due row surfaces the parse error.
func init() {
	driver.MustRegisterCollationUtf8("trainpilot_instant", func(a, b string) int {
		x, ex := time.Parse(time.RFC3339Nano, a)
		y, ey := time.Parse(time.RFC3339Nano, b)
		switch {
		case ex == nil && ey == nil:
			return x.Compare(y)
		case ex == nil:
			return 1
		case ey == nil:
			return -1
		default:
			return strings.Compare(a, b)
		}
	})
}

// DB wraps database/sql while keeping the small API used by the store package.
//
// The connection pool is deliberately limited to one connection. Besides
// matching the previous implementation's serialized access, this is important
// for SQLite connection-local settings such as foreign_keys and busy_timeout,
// and for :memory: databases used by the tests.
//
// Result preserves the package API while delegating to database/sql.
type Result = sql.Result

type DB struct {
	path                string
	closed              atomic.Bool
	db                  *sql.DB
	transactionObserver TransactionObserver
}

type TransactionObserver interface {
	ObserveStoreTransaction(result string)
}

func (d *DB) SetTransactionObserver(observer TransactionObserver) {
	d.transactionObserver = observer
}

func (d *DB) Stats() sql.DBStats { return d.db.Stats() }

// Tx is an explicit BEGIN IMMEDIATE transaction bound to one database
// connection. Only the operations currently required by the store are exposed.
type Tx struct {
	conn     *sql.Conn
	finished bool
}

var ErrRollbackFailed = faults.ErrTransactionUncertain

func Open(path string) (*DB, error) {
	return OpenWithJournalMode(path, "wal")
}

// OpenWithJournalMode configures the single SQLite connection. MEMORY is
// intended for explicitly selected databases with a restoration plan.
func OpenWithJournalMode(path, journalMode string) (out *DB, err error) {
	defer func() { err = classifyError(err) }()
	if journalMode != "wal" && journalMode != "memory" {
		return nil, fmt.Errorf("unsupported SQLite journal mode %q", journalMode)
	}
	separator := "?"
	if strings.Contains(path, "?") {
		separator = "&"
	}
	sqlDB, err := sql.Open("sqlite", path+separator+"_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, fmt.Errorf("open sqlite database: %w", err)
	}

	// A single connection preserves the former wrapper's behaviour, prevents
	// separate :memory: databases from being created by the pool. The DSN
	// applies connection-local PRAGMAs even when database/sql replaces a connection.
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)
	sqlDB.SetConnMaxLifetime(0)

	db := &DB{db: sqlDB, path: path}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := sqlDB.PingContext(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("connect to sqlite database: %w", err)
	}

	var activeJournalMode string
	if err := sqlDB.QueryRowContext(ctx, "PRAGMA journal_mode="+journalMode).Scan(&activeJournalMode); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("configure sqlite journal mode %q: %w", journalMode, err)
	}
	if !strings.EqualFold(activeJournalMode, journalMode) && !(path == ":memory:" && journalMode == "wal" && activeJournalMode == "memory") {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("configure sqlite journal mode %q: active mode is %q", journalMode, activeJournalMode)
	}

	return db, nil
}

func (d *DB) Close() error {
	if d == nil || d.db == nil {
		return nil
	}
	d.closed.Store(true)
	return d.classify(d.db.Close())
}

func (d *DB) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	result, err := d.db.ExecContext(ctx, query, args...)
	return result, d.classify(err)
}

// WithBusyTimeout temporarily shortens SQLite's lock wait on the leased
// connection. Some lock waits do not promptly observe context cancellation.
// The previous setting is restored before the pool can reuse the connection.
func (d *DB) WithBusyTimeout(ctx context.Context, timeout time.Duration, use func(*sql.Conn) error) (err error) {
	conn, err := d.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	var previous int
	if err := conn.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&previous); err != nil {
		return err
	}
	if deadline, ok := ctx.Deadline(); ok {
		timeout = min(timeout, time.Until(deadline))
	}
	milliseconds := max(1, timeout.Milliseconds())
	defer func() {
		restore, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		if _, restoreErr := conn.ExecContext(restore, fmt.Sprintf("PRAGMA busy_timeout=%d", previous)); restoreErr != nil {
			// A replacement gets the DSN settings. Never return an altered
			// connection to callers after an unsuccessful restoration.
			_ = conn.Raw(func(any) error { return sqldriver.ErrBadConn })
			err = errors.Join(err, restoreErr)
		}
	}()
	if _, err := conn.ExecContext(ctx, fmt.Sprintf("PRAGMA busy_timeout=%d", milliseconds)); err != nil {
		return err
	}
	return use(conn)
}

func (d *DB) QueryContext(ctx context.Context, query string, args ...any) (*Rows, error) {
	rows, err := d.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, d.classify(err)
	}
	return &Rows{Rows: rows, classify: d.classify}, nil
}

func (d *DB) QueryRowContext(ctx context.Context, query string, args ...any) *Row {
	return &Row{Row: d.db.QueryRowContext(ctx, query, args...), classify: d.classify}
}

// WithTransaction executes fn in a BEGIN IMMEDIATE transaction. BEGIN
// IMMEDIATE acquires the write reservation at the start of the operation, which
// makes conflicts deterministic for imports and other multi-statement writes.
func (d *DB) WithTransaction(ctx context.Context, fn func(*Tx) error) (err error) {
	defer func() { err = d.classify(err) }()
	result := "begin_error"
	defer func() {
		if d.transactionObserver != nil {
			d.transactionObserver.ObserveStoreTransaction(result)
		}
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	if fn == nil {
		return errors.New("transaction function is nil")
	}

	conn, err := d.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire sqlite connection: %w", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		// Cancellation may be reported after SQLite has begun the transaction.
		// Its state is unknown even though the callback never ran. Closing the
		// physical connection rolls back any open transaction before reuse.
		_ = conn.Raw(func(any) error { return sqldriver.ErrBadConn })
		return fmt.Errorf("begin sqlite transaction: %w", err)
	}
	result = "rollback"

	tx := &Tx{conn: conn}
	rollback := func() error {
		if tx.finished {
			return nil
		}
		tx.finished = true
		rollbackCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, rollbackErr := conn.ExecContext(rollbackCtx, "ROLLBACK")
		if rollbackErr != nil {
			// The transaction state is uncertain (including SQLite's automatic
			// rollback on SQLITE_FULL). Never lend this connection again.
			_ = conn.Raw(func(any) error { return sqldriver.ErrBadConn })
			result = "rollback_error"
		}
		return rollbackErr
	}

	defer func() {
		if recovered := recover(); recovered != nil {
			result = "panic"
			_ = rollback()
			panic(recovered)
		}
	}()

	if err := fn(tx); err != nil {
		if rollbackErr := rollback(); rollbackErr != nil {
			return errors.Join(err, fmt.Errorf("%w: %w", ErrRollbackFailed, rollbackErr))
		}
		return err
	}

	if err := ctx.Err(); err != nil {
		if rollbackErr := rollback(); rollbackErr != nil {
			return errors.Join(err, fmt.Errorf("%w: %w", ErrRollbackFailed, rollbackErr))
		}
		return err
	}

	commitCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := conn.ExecContext(commitCtx, "COMMIT"); err != nil {
		result = "commit_error"
		if rollbackErr := rollback(); rollbackErr != nil {
			return errors.Join(fmt.Errorf("commit sqlite transaction: %w", err), fmt.Errorf("%w: %w", ErrRollbackFailed, rollbackErr))
		}
		return fmt.Errorf("commit sqlite transaction: %w", err)
	}

	tx.finished = true
	result = "commit"

	return nil
}

func (tx *Tx) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if tx == nil || tx.conn == nil {
		return nil, errors.New("invalid transaction")
	}
	if tx.finished {

		return nil, errors.New("transaction already finished")
	}
	if err := ctx.Err(); err != nil {

		return nil, err
	}

	result, err := tx.conn.ExecContext(ctx, query, args...)
	return result, classifyError(err)
}

func (tx *Tx) QueryContext(ctx context.Context, query string, args ...any) (*Rows, error) {
	if tx == nil || tx.conn == nil {
		return nil, errors.New("invalid transaction")
	}
	if tx.finished {
		return nil, errors.New("transaction already finished")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rows, err := tx.conn.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, classifyError(err)
	}
	return &Rows{Rows: rows, classify: classifyError}, nil
}
