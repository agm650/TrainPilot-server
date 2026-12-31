package coordination

import (
	"context"
	"sync"
)

// SessionReferences fences request admission against short purge transactions.
// Long-lived requests/WebSockets pin only their own session, not the database.
type SessionReferences struct {
	mu      sync.Mutex
	readers int
	purging bool
	counts  map[string]int
	changed chan struct{}
}

func NewSessionReferences() *SessionReferences {
	return &SessionReferences{counts: map[string]int{}, changed: make(chan struct{})}
}
func (s *SessionReferences) notify() { close(s.changed); s.changed = make(chan struct{}) }
func (s *SessionReferences) BeginAuthentication(ctx context.Context) (func(), error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		s.mu.Lock()
		if !s.purging {
			s.readers++
			s.mu.Unlock()
			var once sync.Once
			return func() { once.Do(func() { s.mu.Lock(); s.readers--; s.notify(); s.mu.Unlock() }) }, nil
		}
		changed := s.changed
		s.mu.Unlock()
		select {
		case <-changed:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}
func (s *SessionReferences) Pin(id string) func() {
	s.mu.Lock()
	s.counts[id]++
	s.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			s.counts[id]--
			if s.counts[id] == 0 {
				delete(s.counts, id)
			}
			s.notify()
			s.mu.Unlock()
		})
	}
}
func (s *SessionReferences) WithSnapshot(ctx context.Context, run func([]string) error) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		s.mu.Lock()
		if !s.purging && s.readers == 0 {
			s.purging = true
			ids := make([]string, 0, len(s.counts))
			for id := range s.counts {
				ids = append(ids, id)
			}
			s.mu.Unlock()
			defer func() { s.mu.Lock(); s.purging = false; s.notify(); s.mu.Unlock() }()
			return run(ids)
		}
		changed := s.changed
		s.mu.Unlock()
		select {
		case <-changed:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}
