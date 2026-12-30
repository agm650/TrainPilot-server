package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/agm650/TrainPilot-server/internal/sqlite"
)

func TestAnonymousAuditFailuresAreBoundedAndCounted(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "audit.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	for range 1000 {
		s.QueueAudit(ctx, AuditEvent{Action: "auth.authenticate",
			Details: map[string]any{"result": "invalid_access_token"}})
	}
	s.closeAudit()
	stats := s.AuditStats()
	if stats.Aggregated != 999 || stats.Queued != 2 || stats.Written != 2 || stats.Failed != 0 || stats.Dropped != 0 {
		t.Fatalf("audit stats: %+v", stats)
	}
	var rows, count int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*), SUM(CASE WHEN json_extract(details_json,'$.result')='aggregated' THEN json_extract(details_json,'$.count') ELSE 1 END) FROM audit_events`).Scan(&rows, &count); err != nil {
		t.Fatal(err)
	}
	if rows != 2 || count != 1000 {
		t.Fatalf("rows=%d attempts=%d", rows, count)
	}
}

func TestAnonymousAuditCannotConsumeCriticalCapacity(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "audit.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		done <- s.DB.WithTransaction(ctx, func(*sqlite.Tx) error {
			close(entered)
			<-release
			return nil
		})
	}()
	<-entered
	for range 1000 {
		s.QueueAudit(ctx, AuditEvent{Action: "auth.authenticate",
			Details: map[string]any{"result": "invalid_access_token"}})
	}
	s.QueueAudit(ctx, AuditEvent{ActorType: "system", Action: "track.emergency_stop",
		Details: map[string]any{"result": "success"}})
	dropped := s.AuditStats().Dropped
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	s.closeAudit()
	if dropped != 0 {
		t.Fatalf("anonymous traffic caused %d dropped events", dropped)
	}
	var critical int
	if err := s.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM audit_events WHERE action='track.emergency_stop'").Scan(&critical); err != nil {
		t.Fatal(err)
	}
	if critical != 1 {
		t.Fatalf("critical audit rows=%d", critical)
	}
}

func TestAnonymousAuditWindowFlushesAndReopens(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "audit.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	event := AuditEvent{Action: "auth.login", Details: map[string]any{"result": "denied"}}
	s.QueueAudit(ctx, event)
	s.QueueAudit(ctx, event)
	s.audit.mu.Lock()
	until := s.audit.windows[event.Action].until
	s.flushAnonymousAuditLocked(until, false)
	if len(s.audit.windows) != 0 {
		t.Error("expired aggregation window retained")
	}
	s.audit.mu.Unlock()
	s.QueueAudit(ctx, event)
	s.closeAudit()
	if stats := s.AuditStats(); stats.Queued != 3 || stats.Written != 3 || stats.Aggregated != 1 {
		t.Fatalf("window rollover: %+v", stats)
	}
}
