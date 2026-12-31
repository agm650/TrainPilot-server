package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/maintenance"
	"github.com/agm650/TrainPilot-server/internal/store"
)

func TestAuthenticatedRequestPinsSessionUntilHandlerCompletes(t *testing.T) {
	f := newWebsocketFixture(t)
	ctx := context.Background()
	pair, err := f.api.auth.Login(ctx, "alice", "correct-horse-1", "pinned-request", "", "test")
	if err != nil {
		t.Fatal(err)
	}
	db := f.api.store.(*store.Store)
	entered := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{})
	h := f.api.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
		w.WriteHeader(http.StatusNoContent)
	}))
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Authorization", "Bearer "+pair.AccessToken)
	go func() { defer close(done); h.ServeHTTP(httptest.NewRecorder(), r) }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("request not admitted")
	}
	defer func() {
		select {
		case <-done:
		default:
			close(release)
			<-done
		}
	}()
	cutoff := time.Now().Add(-7 * 24 * time.Hour)
	if _, err := db.DB.ExecContext(ctx, `UPDATE sessions SET revoked_at=?,access_expires_at=?,refresh_expires_at=? WHERE id=?`, cutoff.Format(time.RFC3339Nano), cutoff.Format(time.RFC3339Nano), cutoff.Format(time.RFC3339Nano), pair.SessionID); err != nil {
		t.Fatal(err)
	}
	p := maintenance.NewSessionPurger(db, f.api.auth.SessionReferences())
	result, err := p.Batch(ctx, maintenance.BatchRequest{Before: cutoff, Limit: 100})
	if err != nil || result.Protected != 1 || result.Deleted != 0 {
		t.Fatal(result, err)
	}
	close(release)
	<-done
	result, err = p.Batch(ctx, maintenance.BatchRequest{Before: cutoff, Limit: 100})
	if err != nil || result.Deleted != 1 {
		t.Fatal(result, err)
	}
}
