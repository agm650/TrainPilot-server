package coordination

import (
	"context"
	"sync"
)

// mutationReaders registers cancellable readers independently of the domain's
// RWMutex and admission/wait policy. Configuration and routing have separate
// instances. Announce a writer before waiting for its domain write lock.
type mutationReaders struct {
	mu      sync.Mutex
	writers int
	next    uint64
	readers map[uint64]context.CancelFunc
}

func (g *mutationReaders) admit(ctx context.Context) (context.Context, func(), bool) {
	ctx, cancel := context.WithCancel(ctx)
	g.mu.Lock()
	if g.writers > 0 {
		g.mu.Unlock()
		cancel()
		return ctx, func() {}, false
	}
	if g.readers == nil {
		g.readers = map[uint64]context.CancelFunc{}
	}
	g.next++
	id := g.next
	g.readers[id] = cancel
	g.mu.Unlock()
	var once sync.Once
	return ctx, func() { once.Do(func() { g.mu.Lock(); delete(g.readers, id); g.mu.Unlock(); cancel() }) }, true
}

func (g *mutationReaders) announceWriter() func() {
	g.mu.Lock()
	g.writers++
	for _, cancel := range g.readers {
		cancel()
	}
	g.mu.Unlock()
	var once sync.Once
	return func() { once.Do(func() { g.mu.Lock(); g.writers--; g.mu.Unlock() }) }
}
