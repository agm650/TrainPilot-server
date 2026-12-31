package observability

import (
	"sync"
	"testing"
	"time"
)

func TestMaintenanceStorageCollectionDoesNotBlockSafetyMetrics(t *testing.T) {
	m := New("")
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	m.RegisterMaintenanceStorageProbe(func() *uint64 { once.Do(func() { close(entered) }); <-release; n := uint64(123456); return &n })
	gathered := make(chan error, 1)
	go func() { _, err := m.registry.Gather(); gathered <- err }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("probe not called")
	}
	observed := make(chan struct{})
	go func() {
		m.ObserveControlCommand("throttle", "success")
		m.ObserveMaintenance("manual", "success")
		close(observed)
	}()
	select {
	case <-observed:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("storage scrape blocked control metrics")
	}
	close(release)
	if err := <-gathered; err != nil {
		t.Fatal(err)
	}
	m.RegisterMaintenanceStorageProbe(func() *uint64 { return nil })
	families, err := m.registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, family := range families {
		if family.GetName() == "trainpilot_storage_free_known" && family.Metric[0].Gauge.GetValue() != 0 {
			t.Fatal("unknown free space advertised as measured")
		}
	}
}
