package service

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/agm650/TrainPilot-server/internal/auth"
	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/persistence/faults"
)

var ErrLoginRateLimited = errors.New("login temporarily limited")

type LoginRateLimitError struct{ RetryAfter time.Duration }

func (e *LoginRateLimitError) Error() string     { return ErrLoginRateLimited.Error() }
func (e *LoginRateLimitError) Is(err error) bool { return err == ErrLoginRateLimited }

type loginSourceKey struct{}

// WithLoginSource accepts the actual peer IP. No forwarded HTTP header is
// trusted by default. IPv4-mapped IPv6 addresses share the IPv4 counter.
func WithLoginSource(ctx context.Context, source string) context.Context {
	key := "unknown"
	if addr, err := netip.ParseAddr(source); err == nil {
		key = addr.Unmap().String()
	}
	return context.WithValue(ctx, loginSourceKey{}, key)
}

const maxLoginCounters = 4096

type loginCounter struct {
	failures []time.Time
	pending  int
}

// Separate account/IP and IP-only counters without concatenating user input.
type loginCounterKey struct {
	account, source string
	perAccount      bool
}

type loginLimiter struct {
	mu       sync.Mutex
	policy   auth.LoginPolicy
	clock    clock.Clock
	counters map[loginCounterKey]*loginCounter
	active   int
}

func newLoginLimiter(policy auth.LoginPolicy, c clock.Clock) *loginLimiter {
	return &loginLimiter{policy: policy, clock: c, counters: make(map[loginCounterKey]*loginCounter)}
}

// Reserve pending attempts as well as failures. Concurrent bad passwords
// cannot all pass admission just before an account/IP or IP threshold is reached.
func (l *loginLimiter) begin(ctx context.Context, username string) (func(error), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	account := strings.ToLower(strings.TrimSpace(username))
	if len(account) > 32 {
		account = "\x00invalid-account"
	}
	source, _ := ctx.Value(loginSourceKey{}).(string)
	if source == "" {
		source = "unknown"
	}
	keys := [2]loginCounterKey{{account: account, source: source, perAccount: true}, {source: source}}
	limits := [2]int{l.policy.FailuresPerAccount, l.policy.FailuresPerIP}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock.Now()
	for key, c := range l.counters {
		keep := c.failures[:0]
		for _, at := range c.failures {
			if now.Before(at.Add(time.Minute)) {
				keep = append(keep, at)
			}
		}
		c.failures = keep
		if c.pending == 0 && len(c.failures) == 0 {
			delete(l.counters, key)
		}
	}
	for i, key := range keys {
		if c := l.counters[key]; c != nil && len(c.failures)+c.pending >= limits[i] {
			retry := time.Second
			if len(c.failures) >= limits[i] {
				retry = c.failures[len(c.failures)-limits[i]].Add(time.Minute).Sub(now)
			}
			return nil, &LoginRateLimitError{RetryAfter: retry}
		}
	}
	if l.active >= l.policy.ConcurrentChecks {
		return nil, &LoginRateLimitError{RetryAfter: time.Second}
	}
	missing := 0
	for _, key := range keys {
		if l.counters[key] == nil {
			missing++
		}
	}
	if len(l.counters)+missing > maxLoginCounters {
		return nil, &LoginRateLimitError{RetryAfter: time.Minute}
	}
	for _, key := range keys {
		if l.counters[key] == nil {
			l.counters[key] = &loginCounter{}
		}
		l.counters[key].pending++
	}
	l.active++
	var once sync.Once
	return func(err error) {
		once.Do(func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			l.active--
			failed := err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, faults.ErrUnavailable) && !errors.Is(err, ErrStorageUnavailable)
			for _, key := range keys {
				c := l.counters[key]
				c.pending--
				if failed {
					c.failures = append(c.failures, l.clock.Now())
				}
				if c.pending == 0 && len(c.failures) == 0 {
					delete(l.counters, key)
				}
			}
		})
	}, nil
}

// ConfigureLoginPolicy is a composition-time setting, before serving requests.
func (a *AuthService) ConfigureLoginPolicy(policy auth.LoginPolicy) error {
	if err := policy.Validate(); err != nil {
		return err
	}
	a.loginLimiter = newLoginLimiter(policy, a.clock)
	return nil
}
