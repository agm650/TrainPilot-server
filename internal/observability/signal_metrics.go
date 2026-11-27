package observability

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

func (m *Metrics) initSignalMetrics() {
	m.signalCommands = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "trainpilot_signal_commands_total", Help: "Signal dispatch attempts by purpose and bounded result; preempted work may not reach transport."}, []string{"kind", "result"})
	m.signalDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "trainpilot_signal_command_duration_seconds", Help: "Signal dispatch duration, excluding queue and pacing waits.", Buckets: prometheus.DefBuckets}, []string{"kind", "result"})
	m.signalStates = prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "trainpilot_signal_states", Help: "Current signal counts by absence of synchronization or observation; no per-signal labels."}, []string{"state"})
	m.registry.MustRegister(m.signalCommands, m.signalDuration, m.signalStates)
}

func (m *Metrics) ObserveSignalCommand(kind, result string, duration time.Duration) {
	if m == nil {
		return
	}
	kind = bounded(kind, "normal", "recovery", "refresh")
	result = bounded(result, "ok", "failed", "preempted", "unavailable", "timeout")
	m.signalCommands.WithLabelValues(kind, result).Inc()
	m.signalDuration.WithLabelValues(kind, result).Observe(duration.Seconds())
}

func (m *Metrics) SetSignalStateCounts(unsynchronized, commandUnknown, reportUnknown int) {
	if m == nil {
		return
	}
	m.signalStates.WithLabelValues("unsynchronized").Set(float64(unsynchronized))
	m.signalStates.WithLabelValues("command_unknown").Set(float64(commandUnknown))
	m.signalStates.WithLabelValues("report_unknown").Set(float64(reportUnknown))
}
