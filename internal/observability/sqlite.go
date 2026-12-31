package observability

import (
	"database/sql"
	"github.com/prometheus/client_golang/prometheus"
	"os"
)

// SQLite-specific collectors are isolated here. Names and descriptions remain
// compatible with the existing dashboards and alert rules.

func (m *Metrics) registerDatabaseSize(path string) {
	if m == nil || path == "" || path == ":memory:" {
		return
	}
	for _, file := range []struct {
		label string
		path  string
	}{{"database", path}, {"wal", path + "-wal"}} {
		item := file
		m.registry.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{
			Name:        "trainpilot_sqlite_file_size_bytes",
			Help:        "SQLite database and WAL file size in bytes.",
			ConstLabels: prometheus.Labels{"file": item.label},
		}, func() float64 {
			info, err := os.Stat(item.path)
			if err != nil {
				return 0
			}
			return float64(info.Size())
		}))
	}
}

func (m *Metrics) RegisterSQLiteStats(stats func() sql.DBStats) {
	if m == nil || stats == nil {
		return
	}
	m.sqliteStatsOnce.Do(func() {
		m.registry.MustRegister(
			prometheus.NewGaugeFunc(prometheus.GaugeOpts{
				Name: "trainpilot_sqlite_connections_in_use",
				Help: "SQLite connections currently in use.",
			}, func() float64 { return float64(stats().InUse) }),
			prometheus.NewCounterFunc(prometheus.CounterOpts{
				Name: "trainpilot_sqlite_wait_count_total",
				Help: "Total waits for a SQLite connection.",
			}, func() float64 { return float64(stats().WaitCount) }),
			prometheus.NewCounterFunc(prometheus.CounterOpts{
				Name: "trainpilot_sqlite_wait_duration_seconds_total",
				Help: "Total time spent waiting for a SQLite connection.",
			}, func() float64 { return stats().WaitDuration.Seconds() }),
		)
	})
}
