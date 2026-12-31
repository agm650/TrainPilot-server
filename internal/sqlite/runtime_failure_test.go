package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	driver "modernc.org/sqlite"
)

type transactionResults []string

func (r *transactionResults) ObserveStoreTransaction(result string) { *r = append(*r, result) }

func failureDB(t *testing.T) *DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "failure.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func execFailureSQL(t *testing.T, db *DB, query string) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(), query); err != nil {
		t.Fatal(err)
	}
}

func assertRecoveredDB(t *testing.T, db *DB) {
	t.Helper()
	ctx := context.Background()
	var integrity string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("integrity=%s err=%v", integrity, err)
	}
	rows, err := db.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() || rows.Err() != nil {
		t.Fatalf("foreign key violation, err=%v", rows.Err())
	}
}

func TestRuntimeDeferredCommitFailureRollsBack(t *testing.T) {
	db := failureDB(t)
	execFailureSQL(t, db, "CREATE TABLE parent(id INTEGER PRIMARY KEY)")
	execFailureSQL(t, db, "CREATE TABLE child(parent_id INTEGER REFERENCES parent(id) DEFERRABLE INITIALLY DEFERRED)")
	var results transactionResults
	db.SetTransactionObserver(&results)
	err := db.WithTransaction(context.Background(), func(tx *Tx) error {
		_, err := tx.ExecContext(context.Background(), "INSERT INTO child VALUES(42)")
		return err
	})
	var sqliteErr *driver.Error
	if !errors.As(err, &sqliteErr) || sqliteErr.Code()&255 != 19 || errors.Is(err, ErrRollbackFailed) {
		t.Fatalf("deferred constraint commit: %v", err)
	}
	if len(results) != 1 || results[0] != "commit_error" {
		t.Fatal(results)
	}
	var count int
	if err := db.QueryRowContext(context.Background(), "SELECT count(*) FROM child").Scan(&count); err != nil || count != 0 {
		t.Fatalf("count=%d err=%v", count, err)
	}
	assertRecoveredDB(t, db)
}

func TestRuntimeFullDatabaseDiscardsFailedRollbackConnection(t *testing.T) {
	db := failureDB(t)
	execFailureSQL(t, db, "CREATE TABLE payload(value BLOB)")
	execFailureSQL(t, db, "PRAGMA cache_size=77")
	var pages int
	if err := db.QueryRowContext(context.Background(), "PRAGMA page_count").Scan(&pages); err != nil {
		t.Fatal(err)
	}
	// The limit applies to this disposable database, never to the host disk.
	var limit int
	if err := db.QueryRowContext(context.Background(), "PRAGMA max_page_count="+strconv.Itoa(pages)).Scan(&limit); err != nil {
		t.Fatal(err)
	}
	var results transactionResults
	db.SetTransactionObserver(&results)
	err := db.WithTransaction(context.Background(), func(tx *Tx) error {
		_, err := tx.ExecContext(context.Background(), "INSERT INTO payload VALUES(zeroblob(1048576))")
		return err
	})
	var sqliteErr *driver.Error
	if !errors.As(err, &sqliteErr) || sqliteErr.Code()&255 != 13 || !errors.Is(err, ErrRollbackFailed) {
		t.Fatalf("SQLITE_FULL/rollback: %v", err)
	}
	if len(results) != 1 || results[0] != "rollback_error" {
		t.Fatal(results)
	}
	var cache int
	if err := db.QueryRowContext(context.Background(), "PRAGMA cache_size").Scan(&cache); err != nil || cache == 77 {
		t.Fatalf("connection reused: cache=%d err=%v", cache, err)
	}
	for pragma, want := range map[string]int{"foreign_keys": 1, "busy_timeout": 5000} {
		var got int
		if err := db.QueryRowContext(context.Background(), "PRAGMA "+pragma).Scan(&got); err != nil || got != want {
			t.Fatalf("%s=%d err=%v", pragma, got, err)
		}
	}
	execFailureSQL(t, db, "INSERT INTO payload VALUES('recovered')")
	assertRecoveredDB(t, db)
}

func TestRuntimeCommitAndRollbackErrorsAreBothRetained(t *testing.T) {
	db := failureDB(t)
	// Simulate a transaction ended outside the wrapper. Both subsequent
	// COMMIT and ROLLBACK fail on the actual production driver.
	err := db.WithTransaction(context.Background(), func(tx *Tx) error {
		_, err := tx.ExecContext(context.Background(), "ROLLBACK")
		return err
	})
	if err == nil || !errors.Is(err, ErrRollbackFailed) {
		t.Fatalf("lost rollback error: %v", err)
	}
	if err := db.WithTransaction(context.Background(), func(*Tx) error { return nil }); err != nil {
		t.Fatal(err)
	}
	assertRecoveredDB(t, db)
}

func TestRuntimeCancellationPanicAndPoolWait(t *testing.T) {
	db := failureDB(t)
	execFailureSQL(t, db, "CREATE TABLE payload(value TEXT)")
	ctx, cancel := context.WithCancel(context.Background())
	err := db.WithTransaction(ctx, func(tx *Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO payload VALUES('cancelled')"); err != nil {
			return err
		}
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	func() {
		defer func() {
			if got := recover(); got != "injected panic" {
				t.Fatalf("panic=%v", got)
			}
		}()
		_ = db.WithTransaction(context.Background(), func(tx *Tx) error {
			if _, err := tx.ExecContext(context.Background(), "INSERT INTO payload VALUES('panic')"); err != nil {
				t.Fatal(err)
			}
			panic("injected panic")
		})
	}()
	conn, err := db.db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	wait, stop := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer stop()
	called := false
	err = db.WithTransaction(wait, func(*Tx) error { called = true; return nil })
	if !errors.Is(err, context.DeadlineExceeded) || called {
		t.Fatalf("pool acquisition: called=%v err=%v", called, err)
	}
	_ = conn.Close()
	var count int
	if err := db.QueryRowContext(context.Background(), "SELECT count(*) FROM payload").Scan(&count); err != nil || count != 0 {
		t.Fatalf("partial writes: count=%d err=%v", count, err)
	}
	assertRecoveredDB(t, db)
}

func TestRuntimeIndependentWriterContention(t *testing.T) {
	first := failureDB(t)
	// Obtain the same filename without sharing a pool or transaction.
	var name, path string
	var sequence int
	if err := first.QueryRowContext(context.Background(), "PRAGMA database_list").Scan(&sequence, &name, &path); err != nil {
		t.Fatal(err)
	}
	second, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	execFailureSQL(t, second, "PRAGMA busy_timeout=25")
	err = first.WithTransaction(context.Background(), func(*Tx) error {
		called := false
		started := time.Now()
		err := second.WithTransaction(context.Background(), func(*Tx) error { called = true; return nil })
		var sqliteErr *driver.Error
		if called || !errors.As(err, &sqliteErr) || sqliteErr.Code()&255 != 5 {
			t.Fatalf("writer admission: called=%v err=%v", called, err)
		}
		if time.Since(started) > 2*time.Second {
			t.Fatal("writer lock wait exceeded fixture budget")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := second.WithTransaction(context.Background(), func(*Tx) error { return nil }); err != nil {
		t.Fatal(err)
	}
	assertRecoveredDB(t, second)
}

func TestRuntimeBeginFailureDiscardsConnectionWithUncertainTransactionState(t *testing.T) {
	db := failureDB(t)
	execFailureSQL(t, db, "CREATE TABLE payload(value TEXT)")
	execFailureSQL(t, db, "INSERT INTO payload VALUES('committed')")
	execFailureSQL(t, db, "PRAGMA cache_size=77")
	// Reproduce the observable state left when cancellation races with BEGIN:
	// an open transaction reaches the next BEGIN, which fails before its callback.
	execFailureSQL(t, db, "BEGIN IMMEDIATE")
	execFailureSQL(t, db, "INSERT INTO payload VALUES('uncommitted')")
	called := false
	var results transactionResults
	db.SetTransactionObserver(&results)
	err := db.WithTransaction(context.Background(), func(*Tx) error { called = true; return nil })
	if err == nil || called || len(results) != 1 || results[0] != "begin_error" {
		t.Fatal(called, results, err)
	}
	if err := db.WithTransaction(context.Background(), func(tx *Tx) error {
		_, err := tx.ExecContext(context.Background(), "INSERT INTO payload VALUES('recovered')")
		return err
	}); err != nil {
		t.Fatal("failed BEGIN returned a poisoned connection to the pool", err)
	}
	var count int
	if err := db.QueryRowContext(context.Background(), "SELECT count(*) FROM payload").Scan(&count); err != nil || count != 2 {
		t.Fatal("uncommitted write survived connection discard", count, err)
	}
	var cache int
	if err := db.QueryRowContext(context.Background(), "PRAGMA cache_size").Scan(&cache); err != nil || cache == 77 {
		t.Fatal("failed BEGIN reused connection", cache, err)
	}
	assertRecoveredDB(t, db)
}
