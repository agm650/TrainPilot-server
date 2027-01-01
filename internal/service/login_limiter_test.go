package service

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/auth"
	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/persistence"
)

func TestLoginLimiterSlidingWindowNormalizationAndRecovery(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	l := newLoginLimiter(auth.DefaultLoginPolicy(), clk)
	ctx := WithLoginSource(context.Background(), "192.0.2.1")
	for i, name := range []string{"Alice", "ALICE", "alice"} {
		done, err := l.begin(ctx, name)
		if err != nil {
			t.Fatal(i, err)
		}
		done(errors.New("bad password"))
		clk.Advance(10 * time.Second)
	}
	_, err := l.begin(ctx, "aLiCe")
	var limited *LoginRateLimitError
	if !errors.As(err, &limited) || limited.RetryAfter != 30*time.Second {
		t.Fatal(err)
	}
	clk.Advance(30*time.Second - time.Nanosecond)
	if _, err := l.begin(ctx, "alice"); !errors.Is(err, ErrLoginRateLimited) {
		t.Fatal(err)
	}
	clk.Advance(time.Nanosecond)
	done, err := l.begin(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	done(nil)
	if l.active != 0 {
		t.Fatal("slot leaked")
	}
}

func TestLoginLimiterIPCapacityAndBoundedStorage(t *testing.T) {
	clk := clock.NewFake(time.Now())
	l := newLoginLimiter(auth.DefaultLoginPolicy(), clk)
	ctx := WithLoginSource(context.Background(), "::ffff:192.0.2.1")
	for i := 0; i < 3; i++ {
		done, err := l.begin(ctx, fmt.Sprintf("user%d", i))
		if err != nil {
			t.Fatal(err)
		}
		done(errors.New("bad"))
	}
	if _, err := l.begin(WithLoginSource(context.Background(), "192.0.2.1"), "other"); !errors.Is(err, ErrLoginRateLimited) {
		t.Fatal("IP alias bypass", err)
	}
	l = newLoginLimiter(auth.DefaultLoginPolicy(), clk)
	for i := 0; i < maxLoginCounters/2; i++ {
		ctx := WithLoginSource(context.Background(), fmt.Sprintf("2001:db8::%x", i+1))
		done, err := l.begin(ctx, fmt.Sprintf("user%d", i))
		if err != nil {
			t.Fatal(err)
		}
		done(errors.New("bad"))
	}
	if len(l.counters) != maxLoginCounters {
		t.Fatal(len(l.counters))
	}
	if _, err := l.begin(WithLoginSource(context.Background(), "192.0.2.9"), "new-user"); !errors.Is(err, ErrLoginRateLimited) {
		t.Fatal(err)
	}
	clk.Advance(time.Minute)
	done, err := l.begin(ctx, "new-user")
	if err != nil {
		t.Fatal(err)
	}
	done(nil)
	if len(l.counters) != 0 {
		t.Fatal("expired counters retained", len(l.counters))
	}
}

func TestLoginLimiterPendingSlotsCancellationAndIdempotence(t *testing.T) {
	l := newLoginLimiter(auth.DefaultLoginPolicy(), clock.NewFake(time.Now()))
	ctx := context.Background()
	a, err := l.begin(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	b, err := l.begin(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.begin(ctx, "b"); !errors.Is(err, ErrLoginRateLimited) {
		t.Fatal("unbounded checks", err)
	}
	a(context.Canceled)
	a(nil)
	b(nil)
	if l.active != 0 || len(l.counters) != 0 {
		t.Fatal("cancelled or successful attempt counted as failure")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := l.begin(cancelled, "a"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	// Account/IP and IP thresholds include failures and in-flight verification.
	a, _ = l.begin(ctx, "a")
	a(errors.New("bad"))
	a, _ = l.begin(ctx, "a")
	b, _ = l.begin(ctx, "a")
	if _, err := l.begin(ctx, "a"); !errors.Is(err, ErrLoginRateLimited) {
		t.Fatal(err)
	}
	a(errors.New("bad"))
	b(errors.New("bad"))
}

type blockingLoginUsers struct {
	UserRepository
	entered chan struct{}
	release chan struct{}
}

func (s blockingLoginUsers) GetUserByUsername(ctx context.Context, name string) (persistence.UserAuth, error) {
	s.entered <- struct{}{}
	select {
	case <-s.release:
	case <-ctx.Done():
		return persistence.UserAuth{}, ctx.Err()
	}
	return s.UserRepository.GetUserByUsername(ctx, name)
}

func TestLoginLimitsActualCredentialVerificationConcurrency(t *testing.T) {
	svc, users, _, _ := newAuthFixture(t, time.Minute, time.Hour)
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	users.store = blockingLoginUsers{users.store, entered, release}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := svc.Login(context.Background(), "alice", "correct-horse-1", "client", "", "test")
			errs <- err
		}()
	}
	for i := 0; i < 2; i++ {
		select {
		case <-entered:
		case <-time.After(time.Second):
			close(release)
			t.Fatal("verification not admitted")
		}
	}
	_, err := svc.Login(context.Background(), "alice", "correct-horse-1", "third", "", "test")
	close(release)
	wg.Wait()
	if !errors.Is(err, ErrLoginRateLimited) {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
}

func TestLoginLimiterAccountLimitIsIsolatedBySource(t *testing.T) {
	policy := auth.DefaultLoginPolicy()
	policy.FailuresPerIP = 10
	l := newLoginLimiter(policy, clock.NewFake(time.Now()))
	attacker := WithLoginSource(context.Background(), "192.0.2.1")
	for _, name := range []string{"Alice", "ALICE", "alice"} {
		done, err := l.begin(attacker, name)
		if err != nil {
			t.Fatal(err)
		}
		done(errors.New("bad password"))
	}
	if done, err := l.begin(attacker, "alice"); err == nil {
		done(nil)
		t.Fatal("account/IP limit was bypassed")
	} else if !errors.Is(err, ErrLoginRateLimited) {
		t.Fatal(err)
	}
	for _, attempt := range []struct{ source, account string }{
		{"192.0.2.2", "alice"}, // Another source can authenticate the same account.
		{"192.0.2.1", "bob"},   // A higher IP limit permits another account behind NAT.
	} {
		done, err := l.begin(WithLoginSource(context.Background(), attempt.source), attempt.account)
		if err != nil {
			t.Fatalf("independent login was blocked: %+v: %v", attempt, err)
		}
		done(nil)
	}
}

func TestLoginLimiterDefaultIPLimitAggregatesAccounts(t *testing.T) {
	l := newLoginLimiter(auth.DefaultLoginPolicy(), clock.NewFake(time.Now()))
	ctx := WithLoginSource(context.Background(), "192.0.2.1")
	for _, account := range []string{"alice", "bob", "charlie"} {
		done, err := l.begin(ctx, account)
		if err != nil {
			t.Fatal(err)
		}
		done(errors.New("bad password"))
	}
	if done, err := l.begin(ctx, "david"); err == nil {
		done(nil)
		t.Fatal("fourth login was admitted after three failures from the same IP")
	} else if !errors.Is(err, ErrLoginRateLimited) {
		t.Fatal(err)
	}
}

func TestLoginLimiterNATOverrideAndSuccessfulLoginPreserveIPQuota(t *testing.T) {
	policy := auth.DefaultLoginPolicy()
	policy.FailuresPerIP = 5
	l := newLoginLimiter(policy, clock.NewFake(time.Now()))
	ctx := WithLoginSource(context.Background(), "192.0.2.1")
	for i := 0; i < 5; i++ {
		done, err := l.begin(ctx, fmt.Sprintf("failed%d", i))
		if err != nil {
			t.Fatalf("configured IP quota ignored at %d: %v", i, err)
		}
		done(errors.New("bad password"))
		if i == 1 {
			good, err := l.begin(ctx, "valid-user")
			if err != nil {
				t.Fatal(err)
			}
			good(nil)
		}
	}
	if done, err := l.begin(ctx, "different-user"); err == nil {
		done(nil)
		t.Fatal("successful login reset failures or configurable IP quota was bypassed")
	} else if !errors.Is(err, ErrLoginRateLimited) {
		t.Fatal(err)
	}
}

func TestLoginLimiterPendingIPQuotaSpansDifferentAccounts(t *testing.T) {
	policy := auth.DefaultLoginPolicy()
	policy.ConcurrentChecks = 4 // Isolate the per-IP guard from the global check cap.
	l := newLoginLimiter(policy, clock.NewFake(time.Now()))
	ctx := WithLoginSource(context.Background(), "192.0.2.1")
	a, err := l.begin(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	a(errors.New("bad password"))
	b, err := l.begin(ctx, "bob")
	if err != nil {
		t.Fatal(err)
	}
	defer b(nil)
	c, err := l.begin(ctx, "charlie")
	if err != nil {
		t.Fatal(err)
	}
	defer c(nil)
	if done, err := l.begin(ctx, "david"); err == nil {
		done(nil)
		t.Fatal("concurrent requests bypassed the IP quota")
	} else if !errors.Is(err, ErrLoginRateLimited) {
		t.Fatal(err)
	}
}
