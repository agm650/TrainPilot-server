package service

import (
	"errors"
	"time"
)

const DefaultSignalResyncInterval = 50 * time.Millisecond

func (s *SignalService) SetResyncInterval(interval time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		return errors.New("configure signal resync interval before Start")
	}
	if interval < 0 {
		return errors.New("signal resync interval must be non-negative")
	}
	s.resyncInterval = interval
	return nil
}

func (s *SignalService) waitSignalResync(job *signalJob) error {
	if !job.resync || job.restrictive {
		return nil
	}
	s.mu.RLock()
	wait := time.Until(s.lastResyncWrite.Add(s.resyncInterval))
	s.mu.RUnlock()
	if wait <= 0 {
		return nil
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-job.ctx.Done():
		return job.ctx.Err()
	case <-timer.C:
		return nil
	}
}
