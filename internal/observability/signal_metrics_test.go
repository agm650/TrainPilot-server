package observability

import (
	"strings"
	"testing"
	"time"
)

func TestSignalMetricsAreBoundedAndDistinguishRecovery(t *testing.T) {
	m := New(":memory:")
	for _, kind := range []string{"normal", "recovery", "refresh", "secret-signal-id"} {
		m.ObserveSignalCommand(kind, "ok", time.Millisecond)
	}
	for _, result := range []string{"failed", "preempted", "timeout", "unavailable", "secret-error"} {
		m.ObserveSignalCommand("recovery", result, time.Millisecond)
	}
	m.SetSignalStateCounts(3, 2, 1)
	body := scrape(t, m)
	for _, want := range []string{`trainpilot_signal_commands_total{kind="recovery",result="ok"} 1`, `trainpilot_signal_commands_total{kind="refresh",result="ok"} 1`, `trainpilot_signal_commands_total{kind="recovery",result="failed"} 1`, `trainpilot_signal_states{state="unsynchronized"} 3`, `trainpilot_signal_states{state="command_unknown"} 2`, `trainpilot_signal_states{state="report_unknown"} 1`} {
		if !strings.Contains(body, want) {
			t.Fatal("missing metric", want)
		}
	}
	if strings.Contains(body, "secret-") {
		t.Fatal("unbounded identifier leaked into metric label")
	}
	m.SetSignalStateCounts(0, 0, 0)
	if !strings.Contains(scrape(t, m), `trainpilot_signal_states{state="unsynchronized"} 0`) {
		t.Fatal("stale gauges")
	}
}
