package service

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/persistence/faults"
	"github.com/agm650/TrainPilot-server/internal/station"
)

type momentaryKey struct {
	LocomotiveID string
	Number       int
}

type heldMomentaryFunction struct {
	LeaseID, SessionID string
	Address            int
	PendingOff         bool
}

// ConnectClient tracks event streams per authenticated session. Only the last
// stream closing ends its held functions; an unrelated session cannot stop them.
func (c *ControlService) ConnectClient(sessionID string) func(context.Context) error {
	c.momentaryMu.Lock()
	c.clientConnections[sessionID]++
	c.momentaryMu.Unlock()
	var once sync.Once
	return func(ctx context.Context) (err error) {
		once.Do(func() {
			c.momentaryMu.Lock()
			c.clientConnections[sessionID]--
			last := c.clientConnections[sessionID] == 0
			if last {
				c.clientGenerations[sessionID]++
			}
			c.momentaryMu.Unlock()
			if last {
				err = c.StopSessionFunctions(ctx, sessionID)
			}
		})
		return err
	}
}

func (c *ControlService) StopSessionFunctions(ctx context.Context, sessionID string) error {
	release, err := c.commands.acquire(ctx, true)
	if err != nil {
		return err
	}
	defer release()
	return c.stopMomentaryLocked(ctx, func(_ momentaryKey, held heldMomentaryFunction) bool { return held.SessionID == sessionID })
}

func (c *ControlService) stopLeaseMomentaryFunctions(ctx context.Context, leaseID string) error {
	release, err := c.commands.acquire(ctx, true)
	if err != nil {
		return err
	}
	defer release()
	return c.stopMomentaryLocked(ctx, func(_ momentaryKey, held heldMomentaryFunction) bool { return held.LeaseID == leaseID })
}

// The command gate must be held throughout selection, OFF writes and removal.
// Failed OFF writes remain pending and are retried by Sweep, even after expiry.
func (c *ControlService) stopMomentaryLocked(ctx context.Context, matches func(momentaryKey, heldMomentaryFunction) bool) error {
	recoveryErr := c.restoreFunctionOffsLocked(ctx)
	c.momentaryMu.Lock()
	keys := make([]momentaryKey, 0)
	for key, held := range c.momentary {
		if matches(key, held) {
			held.PendingOff = true
			c.momentary[key] = held
			keys = append(keys, key)
		}
	}
	c.momentaryMu.Unlock()
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].LocomotiveID != keys[j].LocomotiveID {
			return keys[i].LocomotiveID < keys[j].LocomotiveID
		}
		return keys[i].Number < keys[j].Number
	})
	var failures []error
	if recoveryErr != nil {
		failures = append(failures, ErrStorageUnavailable, recoveryErr)
	}
	for _, key := range keys {
		c.momentaryMu.Lock()
		held := c.momentary[key]
		c.momentaryMu.Unlock()
		started := time.Now()
		err := station.CheckCommandAllowed(c.station)
		if err == nil {
			err = c.observeStationCommand(ctx, "function", func() error { return c.station.SetLocoFunction(ctx, held.Address, key.Number, false) })
		}
		if err == nil {
			if recordErr := c.store.CompleteFunctionOff(ctx, held.LeaseID, key.Number); recordErr != nil {
				err = errors.Join(ErrStorageUnavailable, recordErr)
			}
		}
		c.observeSafetyResult(ctx, "function_off", started, err)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		c.momentaryMu.Lock()
		delete(c.momentary, key)
		c.momentaryMu.Unlock()
		c.events.Publish(events.LocomotiveFunctionChanged, model.LocomotiveFunctionChanged{LocomotiveID: key.LocomotiveID, Function: key.Number, Enabled: false})
	}
	return errors.Join(failures...)
}

func (c *ControlService) momentarySessionActive(ctx context.Context, sessionID string) (bool, error) {
	session, err := c.store.SessionByID(ctx, sessionID)
	if errors.Is(err, faults.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if session.RevokedAt != nil || !session.AccessExpiry.After(c.clock.Now()) {
		return false, nil
	}
	user, err := c.store.GetUserByID(ctx, session.UserID)
	if errors.Is(err, faults.ErrNotFound) {
		return false, nil
	}
	return err == nil && user.User.Enabled, err
}

func (c *ControlService) restoreFunctionOffsLocked(ctx context.Context) error {
	if !c.recoveredOffs.Load() {
		pending, err := c.store.PendingFunctionOffs(ctx)
		if err != nil {
			return err
		}
		c.momentaryMu.Lock()
		for _, f := range pending {
			key := momentaryKey{LocomotiveID: f.LocomotiveID, Number: f.Number}
			if _, known := c.momentary[key]; !known {
				c.momentary[key] = heldMomentaryFunction{LeaseID: f.LeaseID, SessionID: f.SessionID, Address: f.Address, PendingOff: true}
			}
		}
		c.momentaryMu.Unlock()
		c.recoveredOffs.Store(true)
	}
	return nil
}

func (c *ControlService) sweepMomentaryFunctions(ctx context.Context) error {
	c.momentaryMu.Lock()
	empty := len(c.momentary) == 0
	c.momentaryMu.Unlock()
	if empty && c.recoveredOffs.Load() {
		return nil
	}
	release, err := c.commands.acquire(ctx, true)
	if err != nil {
		return err
	}
	defer release()
	if err := c.restoreFunctionOffsLocked(ctx); err != nil {
		return errors.Join(ErrStorageUnavailable, err)
	}

	c.momentaryMu.Lock()
	heldFunctions := make(map[momentaryKey]heldMomentaryFunction, len(c.momentary))
	for key, held := range c.momentary {
		heldFunctions[key] = held
	}
	c.momentaryMu.Unlock()
	var result error
	for key, held := range heldFunctions {
		pending := held.PendingOff
		if !pending {
			lease, err := c.store.GetLease(ctx, held.LeaseID)
			if err != nil && !errors.Is(err, faults.ErrNotFound) {
				return errors.Join(ErrStorageUnavailable, err)
			}
			pending = err != nil || lease.State != model.LeaseActive || lease.SessionID != held.SessionID || !lease.ExpiresAt.After(c.clock.Now())
			if !pending {
				active, err := c.momentarySessionActive(ctx, held.SessionID)
				if err != nil {
					return errors.Join(ErrStorageUnavailable, err)
				}
				pending = !active
			}
			c.momentaryMu.Lock()
			connections, known := c.clientConnections[held.SessionID]
			c.momentaryMu.Unlock()
			pending = pending || (known && connections == 0)
		}
		if pending {
			err := c.stopMomentaryLocked(ctx, func(candidateKey momentaryKey, _ heldMomentaryFunction) bool {
				return candidateKey == key
			})
			result = errors.Join(result, err)
		}
	}
	return result
}
