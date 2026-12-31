// Package lifecycle tracks application-owned workers without managing hardware.
package lifecycle

import (
	"context"
	"sync"
	"sync/atomic"
)

// Workers has one start/stop lifetime. A new application gets a fresh group.
// Admission and cancellation share a mutex, so Wait never races with Add.
type Workers struct {
	mu      sync.Mutex
	ctx     context.Context
	cancel  context.CancelFunc
	done    chan struct{}
	closing bool
	wg      sync.WaitGroup
	count   atomic.Int64
}

func (g *Workers) Begin(parent context.Context) (context.Context, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ctx != nil || g.closing {
		return nil, false
	}
	g.ctx, g.cancel = context.WithCancel(parent)
	g.done = make(chan struct{})
	return g.ctx, true
}

func (g *Workers) Go(run func(context.Context)) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ctx == nil || g.closing {
		return false
	}
	g.wg.Add(1)
	g.count.Add(1)
	go func() { defer g.wg.Done(); defer g.count.Add(-1); run(g.ctx) }()
	return true
}

func (g *Workers) Cancel() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closing {
		return
	}
	g.closing = true
	if g.cancel != nil {
		g.cancel()
	}
	if g.done == nil {
		g.done = make(chan struct{})
	}
	go func() { g.wg.Wait(); close(g.done) }()
}

func (g *Workers) Wait(ctx context.Context) error {
	g.mu.Lock()
	done := g.done
	g.mu.Unlock()
	if done == nil {
		return nil
	}
	select {
	case <-done:
		return nil
	default:
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (g *Workers) Count() int64 { return g.count.Load() }
