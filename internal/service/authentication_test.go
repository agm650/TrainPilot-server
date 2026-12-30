package service

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/auth"
	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/store"
)

func newAuthFixture(t *testing.T, accessTTL, refreshTTL time.Duration) (*AuthService, *UserService, *store.Store, *clock.Fake) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	clk := clock.NewFake(time.Date(2026, 8, 1, 12, 0, 0, 0, time.UTC))
	users := NewUserServiceWithPasswordParams(db, clk, auth.PasswordParams{Iterations: 100_000, SaltLength: 16, KeyLength: 32})
	if _, err := users.Create(context.Background(), "alice", "Alice", "correct-horse-1", model.RoleDriver, false, false); err != nil {
		t.Fatal(err)
	}
	return NewAuthService(db, users, clk, accessTTL, refreshTTL), users, db, clk
}

func TestAuthenticationLifecycle(t *testing.T) {
	ctx := context.Background()
	authSvc, _, db, clk := newAuthFixture(t, 15*time.Minute, time.Hour)

	if _, err := authSvc.Login(ctx, "alice", "wrong-password", "client", "Client", "test"); err == nil {
		t.Fatal("login with wrong password succeeded")
	}
	pair, err := authSvc.Login(ctx, "alice", "correct-horse-1", "client", "Client", "test")
	if err != nil {
		t.Fatal(err)
	}
	if pair.AccessToken == "" || pair.RefreshToken == "" || pair.SessionID == "" || pair.User.Username != "alice" {
		t.Fatal("incomplete token pair")
	}
	if _, _, err := authSvc.Authenticate(ctx, ""); err == nil {
		t.Fatal("empty token accepted")
	}
	if _, _, err := authSvc.Authenticate(ctx, "invalid"); err == nil {
		t.Fatal("invalid token accepted")
	}
	user, sess, err := authSvc.Authenticate(ctx, pair.AccessToken)
	if err != nil || user.Username != "alice" || sess.ID != pair.SessionID {
		t.Fatalf("unexpected authentication result, error = %v", err)
	}
	stored, err := db.SessionByAccessHash(ctx, auth.HashToken(pair.AccessToken))
	if err != nil || !stored.LastSeenAt.Equal(clk.Now()) {
		t.Fatalf("session last seen = %v, error = %v", stored.LastSeenAt, err)
	}

	refreshed, err := authSvc.Refresh(ctx, pair.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	if refreshed.AccessToken == pair.AccessToken || refreshed.RefreshToken == pair.RefreshToken || refreshed.SessionID != pair.SessionID {
		t.Fatal("refresh did not rotate both tokens on the same session")
	}
	if _, err := authSvc.Refresh(ctx, pair.RefreshToken); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Fatalf("old refresh token error=%v", err)
	}
	if _, _, err := authSvc.Authenticate(ctx, pair.AccessToken); !errors.Is(err, ErrInvalidAccessToken) {
		t.Fatalf("old access token error=%v", err)
	}
	if err := authSvc.Logout(ctx, refreshed.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := authSvc.Authenticate(ctx, refreshed.AccessToken); !errors.Is(err, ErrInvalidAccessToken) {
		t.Fatalf("revoked access token error=%v", err)
	}
	if _, err := authSvc.Refresh(ctx, refreshed.RefreshToken); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Fatalf("revoked refresh token error=%v", err)
	}
}

func TestAuthenticationExpiryAndDisabledUser(t *testing.T) {
	ctx := context.Background()
	authSvc, users, _, clk := newAuthFixture(t, time.Second, 2*time.Second)
	pair, err := authSvc.Login(ctx, "alice", "correct-horse-1", "client", "Client", "test")
	if err != nil {
		t.Fatal(err)
	}
	clk.Advance(time.Second)
	if _, _, err := authSvc.Authenticate(ctx, pair.AccessToken); !errors.Is(err, ErrAccessTokenExpired) {
		t.Fatalf("expired access token error=%v", err)
	}
	clk.Advance(time.Second)
	if _, err := authSvc.Refresh(ctx, pair.RefreshToken); !errors.Is(err, ErrRefreshTokenExpired) {
		t.Fatalf("expired refresh token error=%v", err)
	}

	pair, err = authSvc.Login(ctx, "alice", "correct-horse-1", "client-2", "Client 2", "test")
	if err != nil {
		t.Fatal(err)
	}
	if err := users.SetEnabled(ctx, "alice", false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := authSvc.Authenticate(ctx, pair.AccessToken); err == nil {
		t.Fatal("disabled user's access token accepted")
	}
	if _, err := authSvc.Refresh(ctx, pair.RefreshToken); err == nil {
		t.Fatal("disabled user's refresh token accepted")
	}
}

func TestAuthenticateCoalescesSessionActivityWrites(t *testing.T) {
	ctx := context.Background()
	authSvc, _, db, clk := newAuthFixture(t, time.Hour, 2*time.Hour)
	clk.Advance(250 * time.Millisecond)
	pair, err := authSvc.Login(ctx, "alice", "correct-horse-1", "client", "Client", "test")
	if err != nil {
		t.Fatal(err)
	}
	created := clk.Now()
	clk.Advance(10 * time.Second)
	if _, _, err := authSvc.Authenticate(ctx, pair.AccessToken); err != nil {
		t.Fatal(err)
	}
	session, err := db.SessionByID(ctx, pair.SessionID)
	if err != nil || !session.LastSeenAt.Equal(created) {
		t.Fatalf("recent activity changed lastSeenAt: %v, %v", session.LastSeenAt, err)
	}
	clk.Advance(20 * time.Second)
	if _, _, err := authSvc.Authenticate(ctx, pair.AccessToken); err != nil {
		t.Fatal(err)
	}
	session, err = db.SessionByID(ctx, pair.SessionID)
	if err != nil || !session.LastSeenAt.Equal(clk.Now()) {
		t.Fatalf("stale activity was not recorded: %v, %v", session.LastSeenAt, err)
	}
}

func TestRefreshSingleConsumption(t *testing.T) {
	ctx := context.Background()
	svc, _, db, clk := newAuthFixture(t, time.Minute, time.Hour)
	original, err := svc.Login(ctx, "alice", "correct-horse-1", "client", "Client", "test")
	if err != nil {
		t.Fatal(err)
	}
	expected, err := db.SessionByID(ctx, original.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	type result struct {
		pair TokenPair
		err  error
	}
	results := make(chan result, 16)
	start := make(chan struct{})
	for i := 0; i < cap(results); i++ {
		go func() { <-start; p, e := svc.Refresh(ctx, original.RefreshToken); results <- result{p, e} }()
	}
	close(start)
	successes := 0
	var winner TokenPair
	for i := 0; i < cap(results); i++ {
		r := <-results
		if r.err == nil {
			successes++
			winner = r.pair
		} else if !errors.Is(r.err, ErrInvalidRefreshToken) {
			t.Fatal(r.err)
		}
	}
	if successes != 1 {
		t.Fatalf("successful rotations = %d", successes)
	}
	// A caller which had already read the original row must also lose at the write.
	if err := db.RotateSessionTokens(ctx, expected, "unused-access", "unused-refresh", expected.AccessExpiry, expected.RefreshExpiry, clk.Now); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("stale rotation = %v", err)
	}
	if _, _, err := svc.Authenticate(ctx, original.AccessToken); !errors.Is(err, ErrInvalidAccessToken) {
		t.Fatal("original access token accepted")
	}
	if _, _, err := svc.Authenticate(ctx, winner.AccessToken); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Refresh(ctx, winner.RefreshToken); err != nil {
		t.Fatal(err)
	}
}

func TestRotationRechecksPreviouslyReadSession(t *testing.T) {
	for _, change := range []string{"logout", "disable", "expire"} {
		t.Run(change, func(t *testing.T) {
			ctx := context.Background()
			svc, users, db, clk := newAuthFixture(t, time.Minute, time.Hour)
			p, err := svc.Login(ctx, "alice", "correct-horse-1", "client", "Client", "test")
			if err != nil {
				t.Fatal(err)
			}
			snapshot, err := db.SessionByID(ctx, p.SessionID)
			if err != nil {
				t.Fatal(err)
			}
			want := store.ErrNotFound
			switch change {
			case "logout":
				err = svc.Logout(ctx, p.SessionID)
			case "disable":
				err = users.SetEnabled(ctx, "alice", false)
			case "expire":
				clk.Set(snapshot.RefreshExpiry)
				want = store.ErrSessionExpired
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := db.RotateSessionTokens(ctx, snapshot, "unused-access", "unused-refresh", clk.Now().Add(time.Minute), clk.Now().Add(time.Hour), clk.Now); !errors.Is(err, want) {
				t.Fatalf("rotation after %s returned %v", change, err)
			}
		})
	}
}

func TestVerifiedLoginCannotOutlivePasswordChange(t *testing.T) {
	ctx := context.Background()
	svc, users, _, _ := newAuthFixture(t, time.Minute, time.Hour)
	verified, err := users.verifyCredentials(ctx, "alice", "correct-horse-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := users.SetPassword(ctx, "alice", "correct-horse-2", false); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.newSession(ctx, verified, "client", "Client", "test"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("stale login = %v", err)
	}
}
