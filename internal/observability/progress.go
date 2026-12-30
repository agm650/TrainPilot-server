package observability

import (
	"sync/atomic"
	"time"
)

// WorkerProgress uses monotonic process time to distinguish an idle worker
// which completes cycles from one which has stopped or is blocked.
type WorkerProgress struct {
	last atomic.Pointer[time.Time]
}

func (p *WorkerProgress) Beat() {
	now := time.Now()
	p.last.Store(&now)
}

func (p *WorkerProgress) Stop() { p.last.Store(nil) }

func (p *WorkerProgress) Age() (time.Duration, bool) {
	last := p.last.Load()
	if last == nil {
		return 0, false
	}
	return time.Since(*last), true
}

func (p *WorkerProgress) Healthy(budget time.Duration) bool {
	age, running := p.Age()
	return running && age <= budget
}
