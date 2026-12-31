package observability

import (
	"time"

	"github.com/agm650/TrainPilot-server/internal/buildinfo"
	"github.com/prometheus/client_golang/prometheus"
)

func (m *Metrics) registerFunctionalMetrics() {
	m.stopObligations = prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "trainpilot_control_stop_obligations", Help: "Lease STOP obligations from the last successful inventory, by stage."}, []string{"stage"})
	m.inventoryAvailable = prometheus.NewGauge(prometheus.GaugeOpts{Name: "trainpilot_control_inventory_available", Help: "Whether the last live lease inventory probe succeeded."})
	m.storageInhibited = prometheus.NewGauge(prometheus.GaugeOpts{Name: "trainpilot_control_storage_inhibited", Help: "Whether a storage fault inhibits new driving."})
	m.safetyOutcomes = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "trainpilot_safety_operations_total", Help: "Outcomes of safety command requests and internal STOP attempts."}, []string{"operation", "result"})
	m.safetyCompletion = prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "trainpilot_safety_completion_seconds", Help: "Time from API admission or internal operation start to the server safety operation result; no physical confirmation.", Buckets: []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2, 5, 10}}, []string{"operation", "result"})
	m.authOperations = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "trainpilot_auth_operations_total", Help: "Authentication operation outcomes."}, []string{"operation", "result"})
	m.turnoutsInFlight = prometheus.NewGauge(prometheus.GaugeOpts{Name: "trainpilot_turnout_commands_in_flight", Help: "Turnout command and initialization requests currently in progress."})
	m.feedbackAge = prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "trainpilot_feedback_last_observation_age_seconds", Help: "Age of the most recent accepted observation for a provider class; -1 if unknown."}, []string{"provider"})
	m.persistenceErrors = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "trainpilot_persistence_errors_total", Help: "Store errors, timeouts and cancellations by engine and bounded operation."}, []string{"engine", "operation", "result"})
	info := buildinfo.Current()
	build := prometheus.NewGauge(prometheus.GaugeOpts{Name: "trainpilot_build_info", Help: "Server build metadata.", ConstLabels: prometheus.Labels{"version": info.Version, "commit": info.Commit}})
	build.Set(1)
	m.registry.MustRegister(m.stopObligations, m.inventoryAvailable, m.storageInhibited, m.safetyOutcomes, m.safetyCompletion, m.authOperations, m.turnoutsInFlight, m.feedbackAge, m.persistenceErrors, build)
	// Export a zero baseline so Prometheus can detect the first failed command.
	for _, operation := range []string{"emergency_stop", "track_power_off", "lease_stop", "locomotive_stop", "function_off", "storage_stop", "other"} {
		for _, result := range []string{"success", "denied", "conflict", "not_found", "offline", "error", "other"} {
			m.safetyOutcomes.WithLabelValues(operation, result)
		}
	}
	m.SetStopInventory(false, 0, 0)
	m.SetFeedbackAges(nil)
}

func (m *Metrics) SetStopInventory(available bool, pending, grace int) {
	if m == nil {
		return
	}
	if !available {
		m.inventoryAvailable.Set(0)
		return
	}
	m.stopObligations.WithLabelValues("pending").Set(float64(pending))
	m.stopObligations.WithLabelValues("grace_or_off").Set(float64(grace))
	m.inventoryAvailable.Set(1)
}
func (m *Metrics) SetStorageInhibited(inhibited bool) {
	if m == nil {
		return
	}
	v := 0.0
	if inhibited {
		v = 1
	}
	m.storageInhibited.Set(v)
}
func (m *Metrics) ObserveSafetyCompletion(operation, result string, elapsed time.Duration) {
	if m == nil {
		return
	}
	operation = bounded(operation, "emergency_stop", "track_power_off", "lease_stop", "locomotive_stop", "function_off", "storage_stop")
	result = boundedResult(result)
	m.safetyOutcomes.WithLabelValues(operation, result).Inc()
	m.safetyCompletion.WithLabelValues(operation, result).Observe(elapsed.Seconds())
}
func (m *Metrics) ObserveAuth(operation, result string) {
	if m == nil {
		return
	}
	m.authOperations.WithLabelValues(bounded(operation, "login", "authenticate", "refresh", "logout"),
		bounded(result, "success", "invalid_access_token", "access_token_expired", "invalid_refresh_token", "refresh_token_expired", "storage_unavailable", "denied", "not_found", "error", "rate_limited")).Inc()
}
func (m *Metrics) AddTurnoutInFlight(delta float64) {
	if m != nil {
		m.turnoutsInFlight.Add(delta)
	}
}
func (m *Metrics) SetFeedbackAges(latest map[string]time.Duration) {
	if m == nil {
		return
	}
	for _, provider := range []string{"simulator", "z21-rbus", "dccex", "other"} {
		age := float64(-1)
		if known, ok := latest[provider]; ok {
			age = max(0, known.Seconds())
		}
		m.feedbackAge.WithLabelValues(provider).Set(age)
	}
}

func (m *Metrics) RegisterWorkerProgress(worker string, progress *WorkerProgress, budget time.Duration) {
	if m == nil {
		return
	}
	labels := prometheus.Labels{"worker": bounded(worker, "lease_monitor", "occupancy_freshness", "signal_reconcile")}
	m.registry.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "trainpilot_worker_last_progress_age_seconds", Help: "Age of the last worker cycle; -1 when stopped or not started.", ConstLabels: labels}, func() float64 {
		age, ok := progress.Age()
		if !ok {
			return -1
		}
		return age.Seconds()
	}), prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "trainpilot_worker_ready", Help: "Worker progress within its configured readiness budget.", ConstLabels: labels}, func() float64 {
		if progress.Healthy(budget) {
			return 1
		}
		return 0
	}))
}

func (m *Metrics) RegisterControlSafetyState(snapshot func() (bool, bool, bool)) {
	if m == nil {
		return
	}
	for _, state := range []string{"unknown", "on", "off"} {
		m.registry.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "trainpilot_track_power_state", Help: "Known server-side track power state.", ConstLabels: prometheus.Labels{"state": state}}, func() float64 {
			known, on, _ := snapshot()
			if (!known && state == "unknown") || (known && on && state == "on") || (known && !on && state == "off") {
				return 1
			}
			return 0
		}))
	}
	m.registry.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "trainpilot_emergency_stop_active", Help: "Server emergency stop interlock state."}, func() float64 {
		_, _, active := snapshot()
		if active {
			return 1
		}
		return 0
	}))
}

func (m *Metrics) RegisterManagementReadiness(ready func() bool) {
	if m == nil {
		return
	}
	m.registry.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "trainpilot_management_ready", Help: "Management readiness estimated from inventory, worker progress and any known readiness probe failure."}, func() float64 {
		if ready() {
			return 1
		}
		return 0
	}))
}

func (m *Metrics) RegisterStationLastSeen(lastSeen func() *time.Time) {
	if m == nil {
		return
	}
	m.registry.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "trainpilot_station_last_seen_age_seconds", Help: "Age of the last valid station response; -1 when unknown."}, func() float64 {
		seen := lastSeen()
		if seen == nil {
			return -1
		}
		return max(0, time.Since(*seen).Seconds())
	}))
}
