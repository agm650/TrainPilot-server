package sqlite

import (
	"context"
	sqldriver "database/sql/driver"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	driver "modernc.org/sqlite"
)

type cancellationProbe struct {
	ctx     context.Context
	entered chan struct{}
	once    sync.Once
	wait    bool
}

var cancellationProbes sync.Map
var cancellationProbeID atomic.Int64

func init() {
	driver.MustRegisterDeterministicScalarFunction("trainpilot_test_cancellation", 1, func(_ *driver.FunctionContext, args []sqldriver.Value) (sqldriver.Value, error) {
		value, ok := cancellationProbes.Load(args[0].(int64))
		if !ok {
			return nil, fmt.Errorf("missing cancellation probe")
		}
		probe := value.(*cancellationProbe)
		probe.once.Do(func() { close(probe.entered) })
		if !probe.wait {
			return nil, nil
		}
		<-probe.ctx.Done()
		return nil, probe.ctx.Err()
	})
}

func TestCanceledQueryReleasesRowsAndWALLocks(t *testing.T) {
	db := failureDB(t)
	execFailureSQL(t, db, "CREATE TABLE payload(value TEXT); INSERT INTO payload VALUES('kept')")
	for i := 0; i < 20; i++ {
		ctx, cancel := context.WithCancel(t.Context())
		probe := &cancellationProbe{ctx: ctx, entered: make(chan struct{}), wait: true}
		id := cancellationProbeID.Add(1)
		cancellationProbes.Store(id, probe)
		done := make(chan error, 1)
		go func() {
			rows, err := db.QueryContext(ctx, "SELECT trainpilot_test_cancellation(?), value FROM payload", id)
			if rows != nil {
				err = errors.Join(err, rows.Close())
			}
			done <- err
		}()
		select {
		case <-probe.entered:
		case <-t.Context().Done():
			cancel()
			t.Fatal(t.Context().Err())
		}
		cancel()
		if err := <-done; err == nil {
			t.Fatal("canceled query succeeded")
		}
		cancellationProbes.Delete(id)
		// A leaked driver.Rows can survive connection disposal and keep the WAL
		// pinned. Check the actual checkpoint result, not just its SQL error.
		var busy, log, checkpointed int
		if err := db.QueryRowContext(t.Context(), "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &log, &checkpointed); err != nil || busy != 0 {
			t.Fatalf("iteration %d: checkpoint busy=%d, err=%v", i, busy, err)
		}
		if err := db.WithTransaction(t.Context(), func(*Tx) error { return nil }); err != nil {
			t.Fatalf("iteration %d: writer remained locked: %v", i, err)
		}
	}
	assertRecoveredDB(t, db)
}

func TestCancelAfterCompletedQueryDoesNotInterruptNextOperation(t *testing.T) {
	db := failureDB(t)
	for i := 0; i < 500; i++ {
		ctx, cancel := context.WithCancel(t.Context())
		var got int
		err := db.QueryRowContext(ctx, "SELECT 1").Scan(&got)
		cancel()
		if err != nil || got != 1 {
			t.Fatal(i, got, err)
		}
		if err := db.WithTransaction(t.Context(), func(tx *Tx) error {
			_, err := tx.ExecContext(t.Context(), "SELECT 2")
			return err
		}); err != nil {
			t.Fatalf("iteration %d: completed request interrupted next transaction: %v", i, err)
		}
	}
}

func TestCancellationDuringResultConstructionDoesNotLeakWALReader(t *testing.T) {
	db := failureDB(t)
	execFailureSQL(t, db, "CREATE TABLE payload(value TEXT); INSERT INTO payload VALUES('kept')")
	// The last scalar wakes cancellation immediately before SQLite produces its
	// row. Wide metadata exercises the driver's transfer of ownership to Rows.
	query := "SELECT value," + strings.Repeat("0,", 1022) + "trainpilot_test_cancellation(?) FROM payload"
	canceled := 0
	for i := 0; i < 50; i++ {
		ctx, cancel := context.WithCancel(t.Context())
		// One blocked call guarantees in-flight cancellation even with a single
		// scheduler thread; the other calls exercise the metadata race window.
		probe := &cancellationProbe{ctx: ctx, entered: make(chan struct{}), wait: i == 49}
		id := cancellationProbeID.Add(1)
		cancellationProbes.Store(id, probe)
		done := make(chan error, 1)
		go func() {
			read := func(tx *Tx) error {
				var rows *Rows
				var err error
				if tx == nil {
					rows, err = db.QueryContext(ctx, query, id)
				} else {
					rows, err = tx.QueryContext(ctx, query, id)
				}
				if rows != nil {
					err = errors.Join(err, rows.Close())
				}
				return err
			}
			if i%2 == 0 {
				done <- read(nil)
			} else {
				done <- db.WithTransaction(ctx, read)
			}
		}()
		select {
		case <-probe.entered:
		case <-t.Context().Done():
			cancel()
			t.Fatal(t.Context().Err())
		}
		cancel()
		err := <-done
		cancellationProbes.Delete(id)
		if err != nil {
			var sqliteErr *driver.Error
			expected := errors.Is(err, context.Canceled)
			if errors.As(err, &sqliteErr) {
				code := sqliteErr.Code() & 255
				// With one scheduler thread, our blocked scalar can return its
				// own cancellation error before the driver's interrupt runs.
				expected = expected || code == 9 || (probe.wait && code == 1 && ctx.Err() == context.Canceled)
			}
			if !expected {
				t.Fatal(err)
			}
			canceled++
		}
		var busy, log, checkpointed int
		if err := db.QueryRowContext(t.Context(), "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &log, &checkpointed); err != nil || busy != 0 {
			t.Fatalf("iteration %d: canceled result leaked WAL reader: busy=%d, err=%v", i, busy, err)
		}
	}
	if canceled == 0 {
		t.Fatal("cancellation path was not exercised")
	}
	assertRecoveredDB(t, db)
}
