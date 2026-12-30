package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"github.com/agm650/TrainPilot-server/internal/observability"
	"sync"
	"sync/atomic"
	"time"
)

type AuditEvent struct {
	ID                                                       string
	OccurredAt                                               time.Time
	ActorType, ActorID, Action, TargetType, TargetID, Source string
	Details                                                  any
}

func (s *Store) AddAudit(ctx context.Context, e AuditEvent) error {
	b, err := json.Marshal(e.Details)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO audit_events(id,occurred_at,actor_type,actor_id,action,target_type,target_id,source,details_json) VALUES(?,?,?,?,?,?,?,?,?)`, e.ID, timeText(e.OccurredAt), e.ActorType, e.ActorID, e.Action, e.TargetType, e.TargetID, e.Source, string(b))
	return err
}

const auditQueueSize = 256
const auditWriteBudget = 100 * time.Millisecond

type AuditStats struct{ Queued, Written, Failed, Dropped uint64 }

type auditQueue struct {
	mu                               sync.Mutex
	entries                          chan AuditEvent
	done                             chan struct{}
	closed                           bool
	queued, written, failed, dropped atomic.Uint64
	cancel                           context.CancelFunc
}

func (s *Store) AuditStats() AuditStats {
	a := &s.audit
	return AuditStats{a.queued.Load(), a.written.Load(), a.failed.Load(), a.dropped.Load()}
}

// QueueAudit accepts immutable, preselected details. No database write or
// network sink runs on the calling command path, including emergency STOP.
func (s *Store) QueueAudit(ctx context.Context, e AuditEvent) {
	if e.ID == "" {
		var id [16]byte
		_, _ = rand.Read(id[:])
		e.ID = hex.EncodeToString(id[:])
	}
	if e.OccurredAt.IsZero() {
		e.OccurredAt = time.Now().UTC()
	}
	if e.ActorType == "" || (e.ActorType == "user" && e.ActorID == "") {
		e.ActorType = "unknown"
	}
	if e.Source == "" {
		e.Source = "server"
	}
	if id := observability.OperationID(ctx); id != "" {
		if original, ok := e.Details.(map[string]any); ok {
			details := make(map[string]any, len(original)+1)
			for k, v := range original {
				details[k] = v
			}
			details["operation_id"] = id
			e.Details = details
		}
	}
	a := &s.audit
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		a.dropped.Add(1)
		return
	}
	if a.entries == nil {
		a.entries = make(chan AuditEvent, auditQueueSize)
		a.done = make(chan struct{})
		ctx, cancel := context.WithCancel(context.Background())
		a.cancel = cancel
		go s.writeAudit(ctx)
	}
	select {
	case a.entries <- e:
		a.queued.Add(1)
	default:
		dropped := a.dropped.Add(1)
		if dropped == 1 || dropped%100 == 0 {
			observability.LogOperation(ctx, s.logger, "audit", "queue", "result", "saturated", 0)
		}
	}
}

func (s *Store) writeAudit(worker context.Context) {
	a := &s.audit
	defer close(a.done)
	for event := range a.entries {
		if worker.Err() != nil {
			a.dropped.Add(1)
			continue
		}
		ctx, cancel := context.WithTimeout(worker, auditWriteBudget)
		err := s.AddAudit(ctx, event)
		cancel()
		if err != nil {
			a.failed.Add(1)
			if s.logger != nil {
				s.logger.Warn("audit persistence failed", "component", "audit", "operation", event.Action, "phase", "result", "result", "error", "reason", "storage_unavailable")
			}
		} else {
			a.written.Add(1)
		}
	}
}

func (s *Store) closeAudit() {
	a := &s.audit
	a.mu.Lock()
	if !a.closed {
		a.closed = true
		if a.entries != nil {
			close(a.entries)
		}
	}
	done, cancel := a.done, a.cancel
	a.mu.Unlock()
	if done == nil {
		return
	}
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		if cancel != nil {
			cancel()
		}
		if s.logger != nil {
			s.logger.Warn("audit drain incomplete", "component", "audit", "operation", "shutdown", "phase", "result", "result", "error", "reason", "timeout")
		}
	}
}
