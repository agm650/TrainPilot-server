package service

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station"
)

type invariantReplay struct {
	Domain string   `json:"domain"`
	Steps  []string `json:"steps"`
}

type invariantTrace struct {
	t     *testing.T
	seed  uint64
	steps []string
}

func (r *invariantTrace) require(ok bool, format string, args ...any) {
	r.t.Helper()
	if !ok {
		r.t.Fatalf("%s\nseed=%d trace=%s", fmt.Sprintf(format, args...), r.seed, strings.Join(r.steps, ","))
	}
}

func invariantCampaign(t *testing.T, domain string, operations []string, run func(*invariantTrace, []string)) {
	t.Helper()
	data, err := os.ReadFile("testdata/invariants/regressions.json")
	if err != nil {
		t.Fatal(err)
	}
	var corpus []invariantReplay
	if err := json.Unmarshal(data, &corpus); err != nil {
		t.Fatal(err)
	}
	for i, replay := range corpus {
		if replay.Domain == domain {
			t.Run(fmt.Sprintf("corpus-%d", i), func(t *testing.T) { run(&invariantTrace{t: t}, replay.Steps) })
		}
	}
	steps := 64
	if value := os.Getenv("TRAINPILOT_INVARIANT_STEPS"); value != "" {
		steps, err = strconv.Atoi(value)
		if err != nil || steps < 1 || steps > 100000 {
			t.Fatal("TRAINPILOT_INVARIANT_STEPS must be 1..100000")
		}
	}
	seeds := []uint64{14, 16, 37}
	if value := os.Getenv("TRAINPILOT_INVARIANT_SEED"); value != "" {
		seed, err := strconv.ParseUint(value, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		seeds = []uint64{seed}
	}
	for _, seed := range seeds {
		t.Run(fmt.Sprintf("seed-%d", seed), func(t *testing.T) {
			t.Logf("domain=%s seed=%d transitions=%d", domain, seed, steps)
			rng := rand.New(rand.NewPCG(seed, 19))
			sequence := make([]string, steps)
			for i := range sequence {
				sequence[i] = operations[rng.IntN(len(operations))]
			}
			run(&invariantTrace{t: t, seed: seed}, sequence)
		})
	}
}

func checkLeaseInvariant(leases []model.ControlLease, state model.LeaseState, currentID string, speed, wantSpeed float64) error {
	live := 0
	found := currentID == ""
	for _, lease := range leases {
		if lease.State == model.LeaseActive || lease.State == model.LeaseStopping {
			live++
		}
		if lease.ID == currentID {
			found = true
			if lease.State != state {
				return fmt.Errorf("lease state=%s want=%s", lease.State, state)
			}
		}
	}
	if !found {
		return fmt.Errorf("current lease missing")
	}
	if live > 1 {
		return fmt.Errorf("%d live owners", live)
	}
	if speed != wantSpeed {
		return fmt.Errorf("speed=%v want=%v", speed, wantSpeed)
	}
	return nil
}

// Barrier events make the complete stream observable without polling or sleeps.
func invariantEventBarrier(r *invariantTrace, bus *events.Bus, stream <-chan events.Event, previous *uint64) {
	marker := bus.Publish("invariant.barrier", nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		select {
		case e := <-stream:
			r.require(e.Sequence == *previous+1, "complete stream sequence=%d previous=%d", e.Sequence, *previous)
			*previous = e.Sequence
			if e.Sequence == marker.Sequence {
				return
			}
		case <-ctx.Done():
			r.require(false, "event barrier timeout")
		}
	}
}

func TestGeneratedLeaseSafetyInvariants(t *testing.T) {
	operations := []string{"acquire", "heartbeat", "drive", "stop", "release", "sweep", "advance", "before_expiry", "at_expiry", "on", "off", "emergency"}
	invariantCampaign(t, "lease", operations, func(r *invariantTrace, sequence []string) {
		c, db, sim, clk, user, sess := newControlFixture(r.t)
		ctx := context.Background()
		stream, unsubscribe := c.events.Subscribe(64)
		defer unsubscribe()
		var previous uint64
		now := time.Date(2026, 7, 29, 20, 0, 0, 0, time.UTC)
		var expires, releaseAt time.Time
		var id string
		var state model.LeaseState
		var speed float64
		powered, emergency := false, false
		for _, op := range sequence {
			r.steps = append(r.steps, op)
			var err error
			wantSuccess := true
			switch op {
			case "acquire":
				wantSuccess = state == "" || state == model.LeaseReleased
				var lease model.ControlLease
				lease, err = c.Acquire(ctx, user, sess, "loco-bb26001")
				if wantSuccess {
					id, state, expires = lease.ID, model.LeaseActive, now.Add(15*time.Second)
				}
			case "heartbeat":
				wantSuccess = state == model.LeaseActive && now.Before(expires)
				_, err = c.Heartbeat(ctx, id, sess)
				if wantSuccess {
					expires = now.Add(15 * time.Second)
				}
			case "drive", "stop":
				value := 40
				if op == "stop" {
					value = 0
				}
				wantSuccess = state == model.LeaseActive && now.Before(expires) && (value == 0 || powered && !emergency)
				err = c.Throttle(ctx, user, sess, "loco-bb26001", id, value, station.Forward)
				if wantSuccess {
					speed = float64(value) / 100
					expires = now.Add(15 * time.Second)
				}
			case "release":
				wantSuccess = state == model.LeaseActive
				err = c.Release(ctx, id, sess)
				if wantSuccess {
					state, speed, releaseAt = model.LeaseStopping, 0, now.Add(2*time.Second)
				}
			case "sweep":
				err = c.Sweep(ctx)
				if state == model.LeaseActive && !now.Before(expires) {
					state, speed, releaseAt = model.LeaseStopping, 0, now.Add(2*time.Second)
				} else if state == model.LeaseStopping && !now.Before(releaseAt) {
					state = model.LeaseReleased
				}
			case "advance":
				now = now.Add(2 * time.Second)
				clk.Set(now)
			case "before_expiry", "at_expiry":
				if state == model.LeaseActive && now.Before(expires) {
					now = expires
					if op == "before_expiry" {
						now = now.Add(-time.Nanosecond)
					}
					clk.Set(now)
				}
			case "on", "off":
				powered = op == "on"
				err = c.SetTrackPower(ctx, user, powered)
				if powered {
					emergency = false
				}
			case "emergency":
				err = c.EmergencyStop(ctx, user)
				emergency, speed = true, 0
			default:
				r.require(false, "unknown operation %s", op)
			}
			r.require((err == nil) == wantSuccess, "%s success=%v want=%v err=%v", op, err == nil, wantSuccess, err)
			var leases []model.ControlLease
			if id != "" {
				lease, readErr := db.GetLease(ctx, id)
				r.require(readErr == nil, "read lease: %v", readErr)
				leases = append(leases, lease)
				r.require(lease.ExpiresAt.Equal(expires), "expiry=%v want=%v", lease.ExpiresAt, expires)
				if state == model.LeaseStopping {
					r.require(lease.ReleaseAfter != nil && lease.ReleaseAfter.Equal(releaseAt), "missing STOP obligation: %+v", lease)
				}
			}
			var live int
			readErr := db.DB.QueryRowContext(ctx, "SELECT count(*) FROM control_leases WHERE state IN ('active','stopping')").Scan(&live)
			r.require(readErr == nil && live <= 1, "live owners=%d err=%v", live, readErr)
			r.require(checkLeaseInvariant(leases, state, id, sim.Loco(2601).Speed, speed) == nil, "lease/STOP invariant failed: %+v speed=%v want=%v", leases, sim.Loco(2601).Speed, speed)
			invariantEventBarrier(r, c.events, stream, &previous)
		}
	})
}

func checkRouteInvariant(states [2]string, expected [2]string, occupancy, expectedOccupancy model.OccupancyState) error {
	if states != expected {
		return fmt.Errorf("route states=%v want=%v", states, expected)
	}
	if states[0] != "idle" && states[1] != "idle" {
		return fmt.Errorf("conflicting routes live: %v", states)
	}
	if occupancy != expectedOccupancy {
		return fmt.Errorf("occupancy=%s want=%s", occupancy, expectedOccupancy)
	}
	return nil
}

func TestGeneratedRouteAndOccupancyInvariants(t *testing.T) {
	invariantCampaign(t, "route", []string{"free", "occupied", "unknown", "reserve0", "reserve1", "activate0", "activate1", "release0", "release1", "offline", "online"}, func(r *invariantTrace, sequence []string) {
		routes, railway, db, sim, _ := newRouteFixture(r.t)
		ctx := context.Background()
		defer sim.Close()
		for _, query := range []string{
			"INSERT INTO routes(id,name,state,reserved_by_session) VALUES('conflict','Conflict','idle','')",
			"INSERT INTO route_blocks(route_id,block_id) SELECT 'conflict',block_id FROM route_blocks WHERE route_id='route-a-b'",
			"INSERT INTO route_turnouts(route_id,turnout_id,required_state) SELECT 'conflict',turnout_id,required_state FROM route_turnouts WHERE route_id='route-a-b'",
			"INSERT INTO route_conflicts(route_id,conflict_route_id) VALUES('route-a-b','conflict'),('conflict','route-a-b')",
		} {
			_, err := db.DB.ExecContext(ctx, query)
			r.require(err == nil, "route fixture: %v", err)
		}
		states := [2]string{"idle", "idle"}
		occupancy := model.OccupancyUnknown
		online := true
		ids := [2]string{"route-a-b", "conflict"}
		user, sess := model.User{Role: model.RoleDispatcher}, model.Session{ID: "owner"}
		var observationSequence uint64
		for _, op := range sequence {
			r.steps = append(r.steps, op)
			var err error
			wantSuccess := true
			switch op {
			case "free", "occupied", "unknown":
				occupancy = model.OccupancyState(op)
				observationSequence++
				setRouteOccupancy(r.t, railway, occupancy, observationSequence)
			case "offline", "online":
				online = op == "online"
				if online {
					err = sim.Connect(ctx)
				} else {
					err = sim.Close()
				}
			default:
				i := int(op[len(op)-1] - '0')
				switch op[:len(op)-1] {
				case "reserve":
					wantSuccess = occupancy == model.OccupancyFree && states[i] == "idle" && states[1-i] == "idle"
					err = routes.Reserve(ctx, user, sess, ids[i])
					if wantSuccess {
						states[i] = "reserved"
					}
				case "activate":
					wantSuccess = online && occupancy == model.OccupancyFree && states[i] == "reserved" && states[1-i] == "idle"
					err = routes.Activate(ctx, user, sess, ids[i])
					if wantSuccess {
						states[i] = "active"
					}
				case "release":
					wantSuccess = states[i] != "idle"
					err = routes.Release(ctx, sess, ids[i])
					if wantSuccess {
						states[i] = "idle"
					}
				default:
					r.require(false, "unknown operation: %s", op)
				}
			}
			r.require((err == nil) == wantSuccess, "%s success=%v want=%v err=%v", op, err == nil, wantSuccess, err)
			var actual [2]string
			for i, id := range ids {
				route, readErr := db.GetRoute(ctx, id)
				r.require(readErr == nil, "route read: %v", readErr)
				actual[i] = route.State
			}
			got := railway.occupancy.BlockState("block-a").State
			r.require(checkRouteInvariant(actual, states, got, occupancy) == nil, "route/occupation invariant: states=%v want=%v occupancy=%s want=%s", actual, states, got, occupancy)
		}
	})
}

func TestInvariantMonitorsRejectInjectedViolations(t *testing.T) {
	lease := model.ControlLease{ID: "lease", State: model.LeaseActive}
	if err := checkLeaseInvariant([]model.ControlLease{lease}, model.LeaseActive, lease.ID, .4, .4); err != nil {
		t.Fatal(err)
	}
	for name, check := range map[string]func() error{
		"two owners": func() error {
			return checkLeaseInvariant([]model.ControlLease{lease, lease}, model.LeaseActive, lease.ID, 0, 0)
		},
		"premature release": func() error {
			return checkLeaseInvariant([]model.ControlLease{lease}, model.LeaseStopping, lease.ID, 0, 0)
		},
		"implicit movement": func() error { return checkLeaseInvariant(nil, "", "", .4, 0) },
		"conflicting routes": func() error {
			return checkRouteInvariant([2]string{"active", "reserved"}, [2]string{"active", "reserved"}, model.OccupancyFree, model.OccupancyFree)
		},
		"unsafe activation": func() error {
			return checkRouteInvariant([2]string{"active", "idle"}, [2]string{"reserved", "idle"}, model.OccupancyUnknown, model.OccupancyUnknown)
		},
		"unknown as free": func() error {
			return checkRouteInvariant([2]string{"idle", "idle"}, [2]string{"idle", "idle"}, model.OccupancyFree, model.OccupancyUnknown)
		},
	} {
		t.Run(name, func(t *testing.T) {
			if check() == nil {
				t.Fatal("injected violation accepted")
			}
		})
	}
}

func checkSignalInvariant(states []model.SignalState, protectionValid bool) error {
	for _, state := range states {
		if !protectionValid && state.DesiredAspect != "S" {
			return fmt.Errorf("signal %s opens %s without protection", state.ID, state.DesiredAspect)
		}
	}
	return nil
}

func TestGeneratedSignalRecoveryInvariants(t *testing.T) {
	invariantCampaign(t, "signal", []string{"free", "occupied", "unknown", "advance", "offline", "online", "off", "on", "emergency", "clear", "import"}, func(r *invariantTrace, sequence []string) {
		clk := clock.NewFake(time.Unix(1000, 0))
		s, occupancy, sim, _ := automaticSignalFixture(r.t, false, clk)
		ctx := context.Background()
		knownFree, online, powered, emergency := false, true, true, false
		var observationSequence uint64
		for _, op := range sequence {
			r.steps = append(r.steps, op)
			var err error
			switch op {
			case "free", "occupied", "unknown":
				knownFree = op == "free"
				observationSequence++
				state := model.OccupancyState(op)
				observeAutomaticBlocks(r.t, occupancy, observationSequence, state, state, state)
			case "advance":
				clk.Advance(500 * time.Millisecond)
			case "offline":
				online = false
				err = sim.Close()
				s.ObserveStatus(station.Status{Connectivity: station.Offline, TrackPower: "unknown"})
			case "online":
				online = true
				err = sim.Connect(ctx)
				power := "off"
				if powered {
					power = "on"
				}
				s.ObserveStatus(station.Status{Connectivity: station.Online, TrackPower: power})
			case "off", "on":
				powered = op == "on"
				sim.SetTrackPowerState(powered)
				connectivity := station.Offline
				if online {
					connectivity = station.Online
				}
				power := "off"
				if powered {
					power = "on"
				}
				s.ObserveStatus(station.Status{Connectivity: connectivity, TrackPower: power})
			case "emergency", "clear":
				emergency = op == "emergency"
				s.SetEmergencyStop(emergency)
			case "import":
				knownFree = false
				err = s.ApplyLayout(ctx, func() error { return nil })
			default:
				r.require(false, "unknown signal operation: %s", op)
			}
			r.require(err == nil, "%s: %v", op, err)
			s.reconcile()
			states := s.Snapshot()
			r.require(checkSignalInvariant(states, knownFree && online && powered && !emergency) == nil, "signal protection: %+v", states)
		}
	})
}

func TestSignalInvariantRejectsInjectedOpening(t *testing.T) {
	if checkSignalInvariant([]model.SignalState{{ID: "s", DesiredAspect: "S"}}, false) != nil {
		t.Fatal("restrictive state rejected")
	}
	if checkSignalInvariant([]model.SignalState{{ID: "s", DesiredAspect: "VL"}}, false) == nil {
		t.Fatal("unsafe opening accepted")
	}
}
