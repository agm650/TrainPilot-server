package service

import (
	"context"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/sqlite"
	"github.com/agm650/TrainPilot-server/internal/store"
)

func TestAuditUnavailableDoesNotBlockEmergencyStopOrPowerOff(t *testing.T) {
	ctx := context.Background()
	control, db, sim, _, user, _ := newControlFixture(t)
	if _, err := db.DB.ExecContext(ctx, "DROP TABLE audit_events"); err != nil {
		t.Fatal(err)
	}
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		done <- db.DB.WithTransaction(ctx, func(*sqlite.Tx) error {
			close(entered)
			<-release
			return nil
		})
	}()
	<-entered
	for range 1000 {
		db.QueueAudit(ctx, store.AuditEvent{Action: "auth.authenticate", Details: map[string]any{"result": "invalid_access_token"}})
	}
	commands := make(chan error, 1)
	go func() {
		if err := control.EmergencyStop(ctx, user); err != nil {
			commands <- err
			return
		}
		commands <- control.SetTrackPower(ctx, user, false)
	}()
	var err error
	finished := true
	select {
	case err = <-commands:
	case <-time.After(time.Second):
		finished = false
	}
	close(release)
	if txErr := <-done; txErr != nil {
		t.Fatal(txErr)
	}
	if !finished || err != nil || !sim.Snapshot().EmergencyStop || sim.Snapshot().TrackPower {
		t.Fatalf("audit blocked safety response: finished=%t error=%v", finished, err)
	}
	deadline := time.Now().Add(time.Second)
	for db.AuditStats().Failed < 2 {
		if time.Now().After(deadline) {
			t.Fatalf("audit failures not recorded: %+v", db.AuditStats())
		}
		time.Sleep(time.Millisecond)
	}
}
