package observability

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

func (m *Metrics) initMaintenance() {
	m.maintenanceOnce.Do(func() {
		m.maintenanceRuns = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "trainpilot_maintenance_runs_total", Help: "Retention attempts by bounded trigger and result."}, []string{"trigger", "result"})
		m.maintenanceRecords = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "trainpilot_maintenance_records_total", Help: "Confirmed deleted and protected retention records."}, []string{"type", "result"})
		m.maintenanceAudit = prometheus.NewGauge(prometheus.GaugeOpts{Name: "trainpilot_audit_storage_bytes", Help: "SQLite audit table bytes, excluding indexes."})
		m.maintenanceAuditKnown = prometheus.NewGauge(prometheus.GaugeOpts{Name: "trainpilot_audit_storage_known", Help: "One when the last audit table size measurement is valid."})
		free := prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "trainpilot_storage_free_bytes", Help: "Available bytes on the database filesystem when known."}, func() float64 {
			if n := m.maintenanceFreeSnapshot(); n != nil {
				return float64(*n)
			}
			return 0
		})
		known := prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "trainpilot_storage_free_known", Help: "One when filesystem free space was measured successfully."}, func() float64 {
			if m.maintenanceFreeSnapshot() != nil {
				return 1
			}
			return 0
		})
		m.registry.MustRegister(m.maintenanceRuns, m.maintenanceRecords, m.maintenanceAudit, m.maintenanceAuditKnown, free, known)
	})
}
func (m *Metrics) ObserveMaintenance(trigger, result string) {
	if m == nil {
		return
	}
	m.initMaintenance()
	m.maintenanceRuns.WithLabelValues(bounded(trigger, "startup", "scheduled", "manual"), bounded(result, "success", "error", "busy", "canceled", "timeout", "uncertain")).Inc()
}
func (m *Metrics) ObserveMaintenanceRecords(kind string, deleted, protected int) {
	if m == nil {
		return
	}
	m.initMaintenance()
	kind = bounded(kind, "audit", "sessions", "leases")
	if deleted > 0 {
		m.maintenanceRecords.WithLabelValues(kind, "deleted").Add(float64(deleted))
	}
	if protected > 0 {
		m.maintenanceRecords.WithLabelValues(kind, "protected").Add(float64(protected))
	}
}
func (m *Metrics) SetMaintenanceInventory(audit int64, free *uint64) {
	if m == nil {
		return
	}
	m.initMaintenance()
	m.maintenanceAudit.Set(float64(audit))
	m.maintenanceAuditKnown.Set(1)
	m.maintenanceProbeMu.Lock()
	if m.maintenanceProbe == nil {
		m.maintenanceProbeValue = free
		m.maintenanceProbeAt = time.Now()
	}
	m.maintenanceProbeMu.Unlock()
}

func (m *Metrics) RegisterMaintenanceStorageProbe(probe func() *uint64) {
	if m == nil {
		return
	}
	m.initMaintenance()
	m.maintenanceProbeMu.Lock()
	defer m.maintenanceProbeMu.Unlock()
	m.maintenanceProbe = probe
	m.maintenanceProbeAt = time.Time{}
}
func (m *Metrics) maintenanceFreeSnapshot() *uint64 {
	m.maintenanceProbeMu.Lock()
	defer m.maintenanceProbeMu.Unlock()
	if m.maintenanceProbe != nil && time.Since(m.maintenanceProbeAt) >= time.Second {
		m.maintenanceProbeValue = m.maintenanceProbe()
		m.maintenanceProbeAt = time.Now()
	}
	return m.maintenanceProbeValue
}
func (m *Metrics) MarkMaintenanceInventoryUnknown() {
	if m == nil {
		return
	}
	m.initMaintenance()
	m.maintenanceAuditKnown.Set(0)
}
