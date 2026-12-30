package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/sqlite"
)

func TestReadinessRequiresWritableDatabase(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "readiness.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	if err := s.CheckReady(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.ExecContext(ctx, "PRAGMA query_only=ON"); err != nil {
		t.Fatal(err)
	}
	if err := s.CheckReady(ctx); err == nil {
		t.Fatal("read-only database reported ready")
	}
	if _, err := s.DB.ExecContext(ctx, "PRAGMA query_only=OFF"); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		if err := s.CheckReady(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var count int
	if err := s.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM readiness_probe").Scan(&count); err != nil || count != 1 {
		t.Fatalf("probe rows=%d err=%v", count, err)
	}
}

func TestReadinessWriteProbeRespectsDeadlineUnderExternalContention(t *testing.T) {
	path := filepath.Join(t.TempDir(), "readiness.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	other, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	entered, release, transaction := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		transaction <- other.WithTransaction(context.Background(), func(*sqlite.Tx) error {
			close(entered)
			<-release
			return nil
		})
	}()
	<-entered
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	probe := make(chan error, 1)
	go func() { probe <- s.CheckReady(ctx) }()
	var probeErr error
	timedOut := false
	select {
	case probeErr = <-probe:
	case <-time.After(time.Second):
		timedOut = true
	}
	close(release)
	if err := <-transaction; err != nil {
		t.Fatal(err)
	}
	if timedOut {
		probeErr = <-probe
		t.Errorf("probe exceeded one second with a 200 ms deadline: %v", probeErr)
	}
	if probeErr == nil {
		t.Fatal("blocked write probe reported ready")
	}
	var busyTimeout int
	if err := s.DB.QueryRowContext(context.Background(), "PRAGMA busy_timeout").Scan(&busyTimeout); err != nil || busyTimeout != 5000 {
		t.Fatalf("connection busy_timeout=%d err=%v", busyTimeout, err)
	}
	if err := s.CheckReady(context.Background()); err != nil {
		t.Fatalf("probe did not recover: %v", err)
	}
}

func TestReadinessReadProbeRespectsExclusiveLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "readiness.db")
	s, err := OpenWithJournalMode(path, "memory")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	other, err := sqlite.OpenWithJournalMode(path, "memory")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if _, err := other.ExecContext(context.Background(), "BEGIN EXCLUSIVE"); err != nil {
		t.Fatal(err)
	}
	defer other.ExecContext(context.Background(), "ROLLBACK")
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	started := time.Now()
	err = s.CheckReady(ctx)
	if err == nil || time.Since(started) > time.Second {
		t.Fatalf("exclusive lock probe took %v, err=%v", time.Since(started), err)
	}
}
