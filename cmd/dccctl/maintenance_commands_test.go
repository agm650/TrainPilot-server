package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/maintenance"
)

func TestMaintenanceCLISelectionsOverridesAndPartialReport(t *testing.T) {
	for _, tc := range []struct {
		name     string
		args     []string
		apply    bool
		older    string
		status   int
		complete bool
	}{
		{"default-diagnostic", nil, false, "", 200, true},
		{"selected-diagnostic", []string{"--type", "sessions,leases", "--older-than", "7d", "--dry-run"}, false, "7d", 200, true},
		{"apply", []string{"--type", "audit", "--older-than", "24h", "--apply"}, true, "24h", 200, true},
		{"partial-failure", []string{"--type", "audit", "--apply"}, true, "", 503, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v1/maintenance/purge" || r.Method != "POST" || r.Header.Get("Authorization") != "Bearer saved" {
					t.Error(r.Method, r.URL.Path)
					w.WriteHeader(401)
					return
				}
				called = true
				var request maintenance.Request
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
				}
				if request.Apply != tc.apply || request.OlderThan != tc.older {
					t.Error(request)
				}
				if len(request.Types) == 0 {
					t.Error("missing types")
				}
				report := maintenance.Report{Complete: tc.complete, DryRun: !tc.apply, Results: map[string]maintenance.BatchResult{"audit": {Deleted: 1}}}
				w.WriteHeader(tc.status)
				if tc.status != 200 {
					json.NewEncoder(w).Encode(map[string]any{"status": tc.status, "code": "maintenance_unavailable", "category": "internal", "report": report})
				} else {
					json.NewEncoder(w).Encode(report)
				}
			}))
			defer server.Close()
			statePath := filepath.Join(t.TempDir(), "state.json")
			state := &cliState{Profiles: make(map[string]*savedProfile)}
			profile := state.profile(server.URL, "operator")
			profile.AccessToken = "saved"
			profile.AccessExpiresAt = time.Now().Add(time.Hour)
			if err := saveState(statePath, state); err != nil {
				t.Fatal(err)
			}
			command, err := newRootCommand()
			if err != nil {
				t.Fatal(err)
			}
			var output bytes.Buffer
			command.SetOut(&output)
			command.SetErr(&output)
			args := []string{"--server", server.URL, "--username", "operator", "--state-file", statePath, "maintenance", "purge"}
			args = append(args, tc.args...)
			command.SetArgs(args)
			err = command.ExecuteContext(context.Background())
			if (err != nil) != (tc.status != 200) {
				t.Fatal(err, output.String())
			}
			if !called {
				t.Fatal("maintenance not requested")
			}
			var report maintenance.Report
			if err := json.Unmarshal(output.Bytes(), &report); err != nil {
				t.Fatal(output.String(), err)
			}
			if report.Complete != tc.complete || report.Results["audit"].Deleted != 1 {
				t.Fatal(report)
			}
		})
	}
}
func TestMaintenanceCLIRejectsInvalidFlagsBeforeAuthentication(t *testing.T) {
	for _, args := range [][]string{{"--apply", "--dry-run"}, {"--type", "unknown"}, {"--type", "audit,audit"}, {"--type", "all,sessions"}, {"--older-than", "0d"}, {"--older-than=-1d"}, {"--timeout", "0s"}} {
		command, err := newRootCommand()
		if err != nil {
			t.Fatal(err)
		}
		command.SetArgs(append([]string{"maintenance", "purge"}, args...))
		var output bytes.Buffer
		command.SetOut(&output)
		command.SetErr(&output)
		if err := command.Execute(); err == nil || err.Error() == "--username is required" {
			t.Fatal(args, err)
		}
	}
}
