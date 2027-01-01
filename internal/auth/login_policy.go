package auth

import "errors"

type LoginPolicy struct {
	// FailuresPerAccount applies to one normalized account and source IP.
	// Keep the existing JSON key for configuration-file compatibility.
	FailuresPerAccount int `json:"failuresPerAccountPerMinute"`
	FailuresPerIP      int `json:"failuresPerIPPerMinute"`
	ConcurrentChecks   int `json:"concurrentPasswordChecks"`
}

func DefaultLoginPolicy() LoginPolicy { return LoginPolicy{3, 3, 2} }
func (p LoginPolicy) Validate() error {
	if p.FailuresPerAccount < 1 || p.FailuresPerAccount > 1000 || p.FailuresPerIP < 1 || p.FailuresPerIP > 10000 || p.ConcurrentChecks < 1 || p.ConcurrentChecks > 64 {
		return errors.New("login limits must be positive (account <= 1000, IP <= 10000, concurrent checks <= 64)")
	}
	return nil
}
