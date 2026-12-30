package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"

	"github.com/agm650/TrainPilot-server/internal/observability"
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

type AuditStats struct{ Queued, Written, Failed, Dropped, Aggregated uint64 }

type auditQueue struct {
	mu                               sync.Mutex
	entries                          chan AuditEvent
	anonymous                        chan AuditEvent
	windows                          map[string]*anonymousAuditWindow
	done                             chan struct{}
	closed                           bool
	queued, written, failed, dropped atomic.Uint64
	aggregated                       atomic.Uint64
	cancel                           context.CancelFunc
}

func (s *Store) AuditStats() AuditStats {
	a := &s.audit
	return AuditStats{Queued: a.queued.Load(), Written: a.written.Load(), Failed: a.failed.Load(), Dropped: a.dropped.Load(), Aggregated: a.aggregated.Load()}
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
		a.anonymous = make(chan AuditEvent, 16)
		a.done = make(chan struct{})
		ctx, cancel := context.WithCancel(context.Background())
		a.cancel = cancel
		go s.writeAudit(ctx)
	}
	if anonymousAuditFailure(e) {
		now := time.Now()
		s.flushAnonymousAuditLocked(now, false)
		window := a.windows[e.Action]
		if window != nil {
			window.counts[anonymousAuditResult(e)]++
			window.count++
			a.aggregated.Add(1)
			return
		}
		if a.windows == nil {
			a.windows = make(map[string]*anonymousAuditWindow)
		}
		a.windows[e.Action] = &anonymousAuditWindow{until: now.Add(time.Minute), counts: make(map[string]uint64)}
		s.enqueueAuditLocked(e, a.anonymous)
		return
	}
	s.enqueueAuditLocked(e, a.entries)
}

func (s *Store) enqueueAuditLocked(e AuditEvent, queue chan AuditEvent) {
	a := &s.audit
	select {
	case queue <- e:
		a.queued.Add(1)
	default:
		dropped := a.dropped.Add(1)
		if dropped == 1 || dropped%100 == 0 {
			observability.LogOperation(context.Background(), s.logger, "audit", "queue", "result", "saturated", 0)
		}
	}
}

func (s *Store) writeAudit(worker context.Context) {
	a := &s.audit
	defer close(a.done)
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	critical, anonymous := a.entries, a.anonymous
	for critical != nil || anonymous != nil {
		var event AuditEvent
		var ok bool
		// Drain the reserved queue first. Anonymous traffic has its own capacity.
		select {
		case event, ok = <-critical:
			if !ok {
				critical = nil
				continue
			}
		default:
			select {
			case event, ok = <-critical:
				if !ok {
					critical = nil
					continue
				}
			case event, ok = <-anonymous:
				if !ok {
					anonymous = nil
					continue
				}
			case now := <-ticker.C:
				a.mu.Lock()
				if !a.closed {
					s.flushAnonymousAuditLocked(now, false)
				}
				a.mu.Unlock()
				continue
			}
		}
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
		s.flushAnonymousAuditLocked(time.Now(), true)
		a.closed = true
		if a.entries != nil {
			close(a.entries)
			close(a.anonymous)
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
