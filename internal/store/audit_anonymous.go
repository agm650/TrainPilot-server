package store

import (
	"fmt"
	"time"
)

type anonymousAuditWindow struct {
	until  time.Time
	count  uint64
	counts map[string]uint64
}

func anonymousAuditFailure(e AuditEvent) bool {
	if e.ActorID != "" || e.ActorType != "unknown" {
		return false
	}
	switch e.Action {
	case "auth.authenticate", "auth.login", "auth.refresh":
		return true
	default:
		return false
	}
}

func anonymousAuditResult(e AuditEvent) string {
	details, _ := e.Details.(map[string]any)
	result, _ := details["result"].(string)
	switch result {
	case "missing_token", "invalid_access_token", "access_token_expired",
		"invalid_refresh_token", "refresh_token_expired", "storage_unavailable",
		"denied", "not_found", "error", "rate_limited":
		return result
	default:
		return "other"
	}
}

// Called with audit.mu held. Both the action keys and result keys are bounded.
// The first failure is recorded immediately, subsequent failures are counted.
func (s *Store) flushAnonymousAuditLocked(now time.Time, force bool) {
	for action, window := range s.audit.windows {
		if !force && now.Before(window.until) {
			continue
		}
		if window.count > 0 {
			s.enqueueAuditLocked(AuditEvent{
				ID:         fmt.Sprintf("anonymous-%s-%d", action, now.UnixNano()),
				OccurredAt: now.UTC(), ActorType: "unknown", Action: action,
				TargetType: "account", Source: "server",
				Details: map[string]any{"result": "aggregated", "count": window.count,
					"counts": window.counts, "window_start": window.until.Add(-time.Minute).UTC(),
					"window_end": now.UTC()},
			}, s.audit.anonymous)
		}
		delete(s.audit.windows, action)
	}
}
