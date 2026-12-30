package service

import (
	"context"
	"testing"

	"github.com/agm650/TrainPilot-server/internal/model"
)

func TestOccupancyStorageFailureInvalidatesCachedFreeUntilNewObservation(t *testing.T) {
	f := newOccupancyTestFixture(t, []model.OccupancyProvider{occupancyProvider("external", 1, true, 0)}, []model.OccupancySensorMapping{occupancyMapping("external", "one", "block")})
	observeOccupancy(t, f.service, "external", "one", model.OccupancyFree, 1, nil)
	if got := f.service.BlockState("block").State; got != model.OccupancyFree {
		t.Fatal(got)
	}
	ctx := context.Background()
	if _, err := f.store.DB.ExecContext(ctx, "ALTER TABLE occupancy_sensor_mappings RENAME TO inaccessible_mappings"); err != nil {
		t.Fatal(err)
	}
	if err := f.service.SetProviderAvailable(ctx, "external", false); err == nil {
		t.Fatal("storage failure hidden")
	}
	if got := f.service.BlockState("block").State; got != model.OccupancyUnknown {
		t.Fatalf("cached state after storage loss: %s", got)
	}
	if _, err := f.store.DB.ExecContext(ctx, "ALTER TABLE inaccessible_mappings RENAME TO occupancy_sensor_mappings"); err != nil {
		t.Fatal(err)
	}
	if err := f.service.Recompute(ctx); err != nil {
		t.Fatal(err)
	}
	if got := f.service.BlockState("block").State; got != model.OccupancyUnknown {
		t.Fatalf("old observation reused after recovery: %s", got)
	}
	observeOccupancy(t, f.service, "external", "one", model.OccupancyFree, 2, nil)
	if got := f.service.BlockState("block").State; got != model.OccupancyFree {
		t.Fatal(got)
	}
}
