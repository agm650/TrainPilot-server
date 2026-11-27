package store

import (
	"context"
	"testing"
	"time"
)

func TestRoutingMutationPreemptsOpeningLease(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.SeedDemo(context.Background()); err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- db.WithSignalRoutingSnapshot(context.Background(), func(ctx context.Context, _ SignalRoutingSnapshot) error {
			close(entered)
			<-ctx.Done()
			return ctx.Err()
		})
	}()
	<-entered
	mutation := make(chan error, 1)
	go func() { mutation <- db.ReserveRoute(context.Background(), "route-a-b", "owner") }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("opening not canceled")
		}
	case <-time.After(time.Second):
		t.Fatal("route mutation waited for obsolete opening")
	}
	select {
	case err := <-mutation:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("routing lease did not release")
	}
}

func TestConcurrentRouteReservationsCheckSharedResourcesAtomically(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if err := db.SeedDemo(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB.ExecContext(ctx, `INSERT INTO routes(id,name,state,reserved_by_session) VALUES('other','Other','idle','')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB.ExecContext(ctx, `INSERT INTO route_blocks(route_id,block_id) SELECT 'other',block_id FROM route_blocks WHERE route_id='route-a-b'`); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, id := range []string{"route-a-b", "other"} {
		go func(id string) { <-start; results <- db.ReserveRoute(ctx, id, "owner") }(id)
	}
	close(start)
	success := 0
	for range 2 {
		if <-results == nil {
			success++
		}
	}
	if success != 1 {
		t.Fatal("conflicting reservations admitted", success)
	}
}
