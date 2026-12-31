package service

import "time"

// signalDeliveryState owns business retry/refresh timing for one signal.
// SignalService.mu serializes access. Time is supplied by the service clock;
// transport deadlines and measured latencies never enter this component.
type signalDeliveryState struct {
	retryAt    time.Time
	retryDelay time.Duration
	lastSent   time.Time
}

func (d *signalDeliveryState) failed(now time.Time) {
	if d.retryDelay == 0 {
		d.retryDelay = 250 * time.Millisecond
	} else {
		d.retryDelay *= 2
	}
	if d.retryDelay > 2*time.Second {
		d.retryDelay = 2 * time.Second
	}
	d.retryAt = now.Add(d.retryDelay)
}

func (d *signalDeliveryState) resetRetry() { d.retryAt = time.Time{}; d.retryDelay = 0 }

func (d *signalDeliveryState) sent(now time.Time) { d.resetRetry(); d.lastSent = now }

func (d *signalDeliveryState) retryReady(now time.Time) bool { return !now.Before(d.retryAt) }

func (d *signalDeliveryState) refreshDue(now time.Time, interval time.Duration) bool {
	return interval != 0 && now.Sub(d.lastSent) >= interval
}
