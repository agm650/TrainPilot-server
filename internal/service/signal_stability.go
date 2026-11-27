package service

import (
	"errors"
	"github.com/agm650/TrainPilot-server/internal/model"
	"time"
)

const DefaultSignalOpeningDelay = 500 * time.Millisecond

type signalOpeningFilter struct {
	candidate model.SignalAspectID
	routeID   string
	since     time.Time
}

func signalAspectRank(profile model.SignalProfile, id model.SignalAspectID) int {
	a, _ := profile.Aspect(id)
	switch a.Role {
	case model.SignalRoleCaution:
		return 1
	case model.SignalRoleProceed:
		return 2
	default:
		return 0
	}
}

func (f *signalOpeningFilter) apply(now time.Time, delay time.Duration, profile model.SignalProfile, current, target model.SignalAspectID, routeID string) (model.SignalAspectID, bool) {
	if delay == 0 || signalAspectRank(profile, target) <= signalAspectRank(profile, current) {
		*f = signalOpeningFilter{}
		return target, false
	}
	if f.candidate != target || f.routeID != routeID {
		*f = signalOpeningFilter{candidate: target, routeID: routeID, since: now}
	}
	if now.Sub(f.since) < delay {
		return current, true
	}
	*f = signalOpeningFilter{}
	return target, false
}

// Configure before Start. Durations are real time, independent of a future
// accelerated operating clock. Zero explicitly disables the stability filter.
func (s *SignalService) SetOpeningDelay(delay time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		return errors.New("configure signal opening delay before Start")
	}
	if delay < 0 {
		return errors.New("signal opening delay must be non-negative")
	}
	s.openingDelay = delay
	return nil
}
