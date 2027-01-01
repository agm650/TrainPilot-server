package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDefault(t *testing.T) {
	cfg := Default()
	if cfg.Database.Backend != "sqlite" {
		t.Fatal("backend default", cfg.Database.Backend)
	}
	if cfg.Shutdown.Timeout != 10*time.Second {
		t.Fatal("shutdown default", cfg.Shutdown.Timeout)
	}
	if cfg.HTTP.Listen != "127.0.0.1:8080" {
		t.Fatalf("HTTP listen=%q", cfg.HTTP.Listen)
	}
	if cfg.Diagnostics.Enabled || cfg.Diagnostics.Listen != "127.0.0.1:6060" || !cfg.Diagnostics.Metrics || cfg.Diagnostics.Pprof || cfg.Diagnostics.LogFeedback {
		t.Fatalf("diagnostics defaults=%+v", cfg.Diagnostics)
	}
	if cfg.Admin.Socket != "/tmp/dccd-admin.sock" || cfg.Admin.Mode != 0o660 {
		t.Fatalf("admin defaults=%q %#o", cfg.Admin.Socket, cfg.Admin.Mode)
	}
	if cfg.Database.Path != "./dcc-control.db" || cfg.Database.JournalMode != "wal" || cfg.Station.Driver != "simulator" {
		t.Fatalf("database/station defaults=%q/%q/%q", cfg.Database.Path, cfg.Database.JournalMode, cfg.Station.Driver)
	}
	if cfg.Station.OfflineAfter != 10*time.Second {
		t.Fatalf("station offlineAfter=%v", cfg.Station.OfflineAfter)
	}
	if cfg.Station.AccessoryPulse != 100*time.Millisecond {
		t.Fatalf("station accessoryPulse=%v", cfg.Station.AccessoryPulse)
	}
	if cfg.Security.AccessTokenTTL != 15*time.Minute || cfg.Security.RefreshTokenTTL != 30*24*time.Hour {
		t.Fatalf("security defaults=%v/%v", cfg.Security.AccessTokenTTL, cfg.Security.RefreshTokenTTL)
	}
	if cfg.Control.LeaseTTL != 10*time.Minute || cfg.Control.StopGrace != 2*time.Second || cfg.Control.MonitorPeriod != 250*time.Millisecond {
		t.Fatalf("control defaults=%v/%v/%v", cfg.Control.LeaseTTL, cfg.Control.StopGrace, cfg.Control.MonitorPeriod)
	}
	if cfg.Turnout.ConfirmationTimeout != 2*time.Second {
		t.Fatalf("turnout confirmationTimeout=%v", cfg.Turnout.ConfirmationTimeout)
	}
}

func TestLoginLimitConfiguration(t *testing.T) {
	cfg, err := Load(writeConfig(t, `{}`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Security.LoginLimits.FailuresPerAccount != 3 || cfg.Security.LoginLimits.FailuresPerIP != 3 || cfg.Security.LoginLimits.ConcurrentChecks != 2 {
		t.Fatal(cfg.Security.LoginLimits)
	}
	cfg, err = Load(writeConfig(t, `{"security":{"loginLimits":{"failuresPerAccountPerMinute":4}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Security.LoginLimits.FailuresPerAccount != 4 || cfg.Security.LoginLimits.FailuresPerIP != 3 || cfg.Security.LoginLimits.ConcurrentChecks != 2 {
		t.Fatal("partial config lost defaults", cfg.Security.LoginLimits)
	}
	cfg, err = Load(writeConfig(t, `{"security":{"loginLimits":{"failuresPerIPPerMinute":12}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Security.LoginLimits.FailuresPerAccount != 3 || cfg.Security.LoginLimits.FailuresPerIP != 12 || cfg.Security.LoginLimits.ConcurrentChecks != 2 {
		t.Fatal("NAT override lost defaults", cfg.Security.LoginLimits)
	}
	for _, field := range []string{"failuresPerAccountPerMinute", "failuresPerIPPerMinute", "concurrentPasswordChecks"} {
		for _, value := range []string{"0", "-1", "10001"} {
			_, err := Load(writeConfig(t, `{"security":{"loginLimits":{"`+field+`":`+value+`}}}`))
			if err == nil || !strings.Contains(err.Error(), "security.loginLimits") {
				t.Fatal(field, value, err)
			}
		}
	}
}

func TestMaintenancePolicyConfiguration(t *testing.T) {
	cfg, err := Load(writeConfig(t, `{}`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Maintenance.Sessions != "7d" || cfg.Maintenance.Audit != "14d" || cfg.Maintenance.Leases != "7d" || cfg.Maintenance.BackupRetention != "7d" || cfg.Maintenance.RunAt != "01:00" || cfg.Maintenance.BatchSize != 100 {
		t.Fatal(cfg.Maintenance)
	}
	cfg, err = Load(writeConfig(t, `{"maintenance":{"audit":"21d","sessions":"48h","runAt":"02:30","batchSize":25}}`))
	if err != nil || cfg.Maintenance.Audit != "21d" || cfg.Maintenance.Leases != "7d" || cfg.Maintenance.RunAt != "02:30" {
		t.Fatal(cfg.Maintenance, err)
	}
	for _, body := range []string{`{"audit":"0d"}`, `{"sessions":"-1h"}`, `{"leases":"forever"}`, `{"backupRetention":"0s"}`, `{"runAt":"25:00"}`, `{"batchSize":0}`, `{"batchSize":1001}`} {
		if _, err := Load(writeConfig(t, `{"maintenance":`+body+`}`)); err == nil {
			t.Fatal("invalid retention accepted", body)
		}
	}
}

func TestBackendSelectorCompatibilityAndUnknownRefusal(t *testing.T) {
	for _, body := range []string{`{}`, `{"database":{"backend":""}}`, `{"database":{"backend":"sqlite"}}`} {
		cfg, err := Load(writeConfig(t, body))
		if err != nil || cfg.Database.Backend != "sqlite" {
			t.Fatal(cfg.Database, err)
		}
	}
	for _, backend := range []string{"postgresql", "mariadb", "SQLite", "sqlite "} {
		_, err := Load(writeConfig(t, `{"database":{"backend":"`+backend+`"}}`))
		if err == nil || !strings.Contains(err.Error(), "database.backend") {
			t.Fatal(backend, err)
		}
	}
}

func TestShutdownTimeoutConfiguration(t *testing.T) {
	for _, body := range []string{`{}`, `{"shutdown":{"timeout":"20s"}}`} {
		cfg, err := Load(writeConfig(t, body))
		want := 10 * time.Second
		if body != `{}` {
			want = 20 * time.Second
		}
		if err != nil || cfg.Shutdown.Timeout != want {
			t.Fatal(cfg.Shutdown, err)
		}
	}
	for _, value := range []string{"bad", "0s", "-1s"} {
		_, err := Load(writeConfig(t, `{"shutdown":{"timeout":"`+value+`"}}`))
		if err == nil || !strings.Contains(err.Error(), "shutdown.timeout") {
			t.Fatal(value, err)
		}
	}
}

func TestLoadEmptyPathReturnsDefaults(t *testing.T) {
	cfg, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTP.Listen != Default().HTTP.Listen {
		t.Fatalf("listen=%q", cfg.HTTP.Listen)
	}
	if cfg.Station.OfflineAfter != 10*time.Second {
		t.Fatalf("station offlineAfter=%v", cfg.Station.OfflineAfter)
	}
	cfg, err = Load(writeConfig(t, `{}`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Station.AccessoryPulse != 100*time.Millisecond {
		t.Fatalf("absent station accessoryPulse=%v", cfg.Station.AccessoryPulse)
	}
}

func TestSignallingRefreshConfiguration(t *testing.T) {
	if Default().Signalling.RefreshInterval != 0 {
		t.Fatal("refresh must be opt-in")
	}
	for _, value := range []string{"0s", "500ms"} {
		cfg, err := Load(writeConfig(t, `{"signalling":{"refreshInterval":"`+value+`"}}`))
		if err != nil {
			t.Fatal(err)
		}
		want, _ := time.ParseDuration(value)
		if cfg.Signalling.RefreshInterval != want {
			t.Fatal(cfg.Signalling)
		}
	}
	for _, value := range []string{"bad", "-1ms"} {
		_, err := Load(writeConfig(t, `{"signalling":{"refreshInterval":"`+value+`"}}`))
		if err == nil || !strings.Contains(err.Error(), "signalling.refreshInterval") {
			t.Fatal(value, err)
		}
	}
}

func TestSignallingSafetyBudget(t *testing.T) {
	if Default().Signalling.SafetyDispatchBudget != 100*time.Millisecond {
		t.Fatal("default budget")
	}
	cfg, err := Load(writeConfig(t, `{"signalling":{"safetyDispatchBudget":"250ms"}}`))
	if err != nil || cfg.Signalling.SafetyDispatchBudget != 250*time.Millisecond {
		t.Fatal(cfg.Signalling, err)
	}
	for _, value := range []string{"bad", "0s", "-1ms"} {
		_, err := Load(writeConfig(t, `{"signalling":{"safetyDispatchBudget":"`+value+`"}}`))
		if err == nil || !strings.Contains(err.Error(), "signalling.safetyDispatchBudget") {
			t.Fatal(value, err)
		}
	}
}

func TestLoadDatabaseJournalMode(t *testing.T) {
	cfg, err := Load(writeConfig(t, `{"database":{"journalMode":"memory"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Database.JournalMode != "memory" {
		t.Fatalf("database.journalMode=%q", cfg.Database.JournalMode)
	}
	if _, err := Load(writeConfig(t, `{"database":{"journalMode":"off"}}`)); err == nil {
		t.Fatal("unsupported journal mode accepted")
	}
}

func TestLoadParsesStationOfflineAfter(t *testing.T) {
	for _, tc := range []struct {
		text string
		want time.Duration
	}{
		{"500ms", 500 * time.Millisecond},
		{"30s", 30 * time.Second},
		{"1m", time.Minute},
	} {
		t.Run(tc.text, func(t *testing.T) {
			cfg, err := Load(writeConfig(t, `{"station":{"offlineAfter":"`+tc.text+`"}}`))
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Station.OfflineAfter != tc.want {
				t.Fatalf("station offlineAfter=%v want %v", cfg.Station.OfflineAfter, tc.want)
			}
		})
	}
}

func TestLoadParsesStationAccessoryPulse(t *testing.T) {
	for _, tc := range []struct {
		text string
		want time.Duration
	}{
		{"25ms", 25 * time.Millisecond},
		{"250ms", 250 * time.Millisecond},
		{"1s", time.Second},
	} {
		t.Run(tc.text, func(t *testing.T) {
			cfg, err := Load(writeConfig(t, `{"station":{"accessoryPulse":"`+tc.text+`"}}`))
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Station.AccessoryPulse != tc.want {
				t.Fatalf("station accessoryPulse=%v want %v", cfg.Station.AccessoryPulse, tc.want)
			}
		})
	}
}

func TestLoadParsesTurnoutConfirmationTimeout(t *testing.T) {
	cfg, err := Load(writeConfig(t, `{"turnout":{"confirmationTimeout":"750ms"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Turnout.ConfirmationTimeout != 750*time.Millisecond {
		t.Fatalf("turnout confirmationTimeout=%v", cfg.Turnout.ConfirmationTimeout)
	}
}

func TestLoadParsesDurationsAndOverrides(t *testing.T) {
	path := writeConfig(t, `{
		"http":{"listen":"0.0.0.0:9090"},
		"diagnostics":{"enabled":true,"listen":"127.0.0.1:9091","metrics":false,"pprof":true},
		"admin":{"socket":"/tmp/trainpilot.sock","mode":384},
		"database":{"path":"/tmp/trainpilot.db"},
		"station":{"driver":"z21","address":"192.0.2.10","port":21105,"transport":"udp"},
		"security":{"accessTokenTTL":"30m","refreshTokenTTL":"48h"},
		"control":{"leaseTTL":"20s","stopGrace":"3s","monitorPeriod":"500ms"},
		"testAPI":true,
		"seedDemo":true
	}`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTP.Listen != "0.0.0.0:9090" || cfg.Admin.Socket != "/tmp/trainpilot.sock" || cfg.Database.Path != "/tmp/trainpilot.db" {
		t.Fatalf("unexpected paths: %+v", cfg)
	}
	if !cfg.Diagnostics.Enabled || cfg.Diagnostics.Listen != "127.0.0.1:9091" || cfg.Diagnostics.Metrics || !cfg.Diagnostics.Pprof {
		t.Fatalf("diagnostics=%+v", cfg.Diagnostics)
	}
	if cfg.Security.AccessTokenTTL != 30*time.Minute || cfg.Security.RefreshTokenTTL != 48*time.Hour {
		t.Fatalf("security durations=%v/%v", cfg.Security.AccessTokenTTL, cfg.Security.RefreshTokenTTL)
	}
	if cfg.Control.LeaseTTL != 20*time.Second || cfg.Control.StopGrace != 3*time.Second || cfg.Control.MonitorPeriod != 500*time.Millisecond {
		t.Fatalf("control durations=%v/%v/%v", cfg.Control.LeaseTTL, cfg.Control.StopGrace, cfg.Control.MonitorPeriod)
	}
	if !cfg.TestAPI || !cfg.SeedDemo {
		t.Fatal("boolean options were not loaded")
	}
}

func TestLoadErrors(t *testing.T) {
	t.Run("missing file", func(t *testing.T) {
		if _, err := Load(filepath.Join(t.TempDir(), "missing.json")); err == nil {
			t.Fatal("expected read error")
		}
	})
	t.Run("invalid json", func(t *testing.T) {
		if _, err := Load(writeConfig(t, `{`)); err == nil {
			t.Fatal("expected JSON error")
		}
	})

	invalidDurations := []struct {
		name string
		json string
	}{
		{"access token", `{"security":{"accessTokenTTL":"bad"}}`},
		{"refresh token", `{"security":{"refreshTokenTTL":"bad"}}`},
		{"lease", `{"control":{"leaseTTL":"bad"}}`},
		{"stop grace", `{"control":{"stopGrace":"bad"}}`},
		{"monitor", `{"control":{"monitorPeriod":"bad"}}`},
	}
	for _, tc := range invalidDurations {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Load(writeConfig(t, tc.json)); err == nil {
				t.Fatal("expected duration error")
			}
		})
	}

	for _, value := range []string{"bad", "0s", "-1s"} {
		t.Run("station offline after "+value, func(t *testing.T) {
			_, err := Load(writeConfig(t, `{"station":{"offlineAfter":"`+value+`"}}`))
			if err == nil {
				t.Fatal("expected duration error")
			}
			if !strings.Contains(err.Error(), "station.offlineAfter") {
				t.Fatalf("error=%q does not identify station.offlineAfter", err)
			}
		})
	}

	for _, value := range []string{"bad", "0s", "-1ms"} {
		t.Run("station accessory pulse "+value, func(t *testing.T) {
			_, err := Load(writeConfig(t, `{"station":{"accessoryPulse":"`+value+`"}}`))
			if err == nil {
				t.Fatal("expected duration error")
			}
			if !strings.Contains(err.Error(), "station.accessoryPulse") {
				t.Fatalf("error=%q does not identify station.accessoryPulse", err)
			}
		})
	}

	for _, value := range []string{"bad", "0s", "-1ms"} {
		t.Run("turnout confirmation timeout "+value, func(t *testing.T) {
			_, err := Load(writeConfig(t, `{"turnout":{"confirmationTimeout":"`+value+`"}}`))
			if err == nil {
				t.Fatal("expected duration error")
			}
			if !strings.Contains(err.Error(), "turnout.confirmationTimeout") {
				t.Fatalf("error=%q does not identify turnout.confirmationTimeout", err)
			}
		})
	}

	for _, tc := range []struct {
		name string
		json string
	}{
		{"http listen", `{"http":{"listen":""}}`},
		{"admin socket", `{"admin":{"socket":""}}`},
		{"database path", `{"database":{"path":""}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Load(writeConfig(t, tc.json)); err == nil {
				t.Fatal("expected required field error")
			}
		})
	}

	for _, tc := range []struct {
		name string
		json string
	}{
		{"missing diagnostics listen", `{"diagnostics":{"enabled":true,"listen":""}}`},
		{"invalid diagnostics listen", `{"diagnostics":{"enabled":true,"listen":"localhost"}}`},
		{"shared diagnostics listen", `{"diagnostics":{"enabled":true,"listen":"127.0.0.1:8080"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Load(writeConfig(t, tc.json)); err == nil {
				t.Fatal("expected diagnostics validation error")
			}
		})
	}
}

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDCCEXTurnoutMode(t *testing.T) {
	for _, tc := range []struct {
		body  string
		mode  string
		valid bool
	}{
		{`{}`, "raw", true},
		{`{"station":{"driver":"dccex"}}`, "raw", true},
		{`{"station":{"driver":"dccex","dccexTurnoutMode":"raw"}}`, "raw", true},
		{`{"station":{"driver":"dccex","dccexTurnoutMode":"declared","dccexTurnoutIdentity":"bench-1"}}`, "declared", true},
		{`{"station":{"dccexTurnoutMode":"declared"}}`, "", false},
		{`{"station":{"driver":"z21","dccexTurnoutMode":"declared"}}`, "", false},
		{`{"station":{"driver":"dccex","dccexTurnoutMode":""}}`, "", false},
		{`{"station":{"driver":"dccex","dccexTurnoutMode":"auto"}}`, "", false},
	} {
		t.Run(tc.body, func(t *testing.T) {
			cfg, err := Load(writeConfig(t, tc.body))
			if !tc.valid {
				if err == nil || !strings.Contains(err.Error(), "station.dccexTurnoutMode") {
					t.Fatalf("invalid mode: %v", err)
				}
				return
			}
			if err != nil || string(cfg.Station.DCCEXTurnoutMode) != tc.mode {
				t.Fatalf("mode=%s err=%v", cfg.Station.DCCEXTurnoutMode, err)
			}
		})
	}
}

func TestDCCEXTurnoutIdentityRequiredAndValidated(t *testing.T) {
	for _, identity := range []string{"", " bench", "bench ", strings.Repeat("a", 129), "bench\nother"} {
		body, err := json.Marshal(map[string]any{"station": map[string]string{"driver": "dccex", "dccexTurnoutMode": "declared", "dccexTurnoutIdentity": identity}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Load(writeConfig(t, string(body))); err == nil || !strings.Contains(err.Error(), "dccexTurnoutIdentity") {
			t.Fatalf("identity %q accepted: %v", identity, err)
		}
	}
}

func TestSignallingOpeningDelay(t *testing.T) {
	if Default().Signalling.OpeningDelay != 500*time.Millisecond {
		t.Fatal("wrong default")
	}
	for _, value := range []string{"0s", "100ms", "2s"} {
		cfg, err := Load(writeConfig(t, `{"signalling":{"openingDelay":"`+value+`"}}`))
		want, _ := time.ParseDuration(value)
		if err != nil || cfg.Signalling.OpeningDelay != want {
			t.Fatal(cfg.Signalling, err)
		}
	}
	for _, value := range []string{"-1ms", "invalid"} {
		if _, err := Load(writeConfig(t, `{"signalling":{"openingDelay":"`+value+`"}}`)); err == nil {
			t.Fatal("invalid opening delay accepted", value)
		}
	}
}

func TestSignallingResyncInterval(t *testing.T) {
	if Default().Signalling.ResyncInterval != 50*time.Millisecond {
		t.Fatal("wrong default")
	}
	for _, value := range []string{"0s", "25ms", "1s"} {
		c, err := Load(writeConfig(t, `{"signalling":{"resyncInterval":"`+value+`"}}`))
		want, _ := time.ParseDuration(value)
		if err != nil || c.Signalling.ResyncInterval != want {
			t.Fatal(c.Signalling, err)
		}
	}
	for _, value := range []string{"-1ms", "invalid"} {
		if _, err := Load(writeConfig(t, `{"signalling":{"resyncInterval":"`+value+`"}}`)); err == nil {
			t.Fatal("invalid interval accepted")
		}
	}
}

func TestDiagnosticLoggingConfiguration(t *testing.T) {
	defaults := Default()
	if defaults.Logging.Format != "text" || defaults.Logging.Level != "info" {
		t.Fatal("unexpected logging defaults")
	}
	for _, tc := range []struct {
		body  string
		valid bool
	}{
		{`{"logging":{"format":"json","level":"debug"}}`, true},
		{`{"logging":{"format":"xml"}}`, false},
		{`{"logging":{"level":"verbose"}}`, false},
	} {
		path := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(path, []byte(tc.body), 0600); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load(path)
		if (err == nil) != tc.valid {
			t.Fatalf("logging config validity=%t, err=%v", tc.valid, err)
		}
		if tc.valid && (cfg.Logging.Format != "json" || cfg.Logging.Level != "debug") {
			t.Fatal("logging config ignored")
		}
	}
}
