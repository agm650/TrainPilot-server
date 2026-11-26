package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/agm650/TrainPilot-server/internal/client"
	"github.com/agm650/TrainPilot-server/internal/diagnostic"
)

func TestDiagnosticServerCommandResolvesAspectAndDryRun(t *testing.T) {
	var writes atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/system/info":
			_, _ = io.WriteString(w, `{"station":{"driver":"z21"}}`)
		case "GET /api/v1/signals":
			_, _ = io.WriteString(w, `{"items":[{"definition":{"id":"s10","endpoint":{"kind":"dcc-extended","linearAddress":10,"aspectCodes":{"stop":0,"clear":1}}}}]}`)
		case "PUT /api/v1/signals/s10/aspect":
			writes.Add(1)
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["aspect"] != "clear" {
				t.Errorf("body=%v", body)
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		}
	}))
	defer s.Close()
	for _, dry := range []bool{true, false} {
		cmd := newDiagnosticCommand(&commandContext{client: client.New(s.URL)})
		args := []string{"extended-accessory", "--driver", "z21", "--address", "10", "--aspect", "1"}
		if dry {
			args = append(args, "--dry-run")
		}
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetArgs(args)
		if err := cmd.ExecuteContext(context.Background()); err != nil {
			t.Fatal(err)
		}
		var r diagnostic.Record
		if err := json.Unmarshal(out.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		if r.SignalID != "s10" || r.SignalAspect != "clear" || r.PhysicalState != "unknown" {
			t.Fatal(r)
		}
		if dry && writes.Load() != 0 || !dry && writes.Load() != 1 {
			t.Fatal("unexpected aspect writes", writes.Load())
		}
	}
}

func TestDiagnosticServerCommandRequiresAuthenticationAndSupportsHelp(t *testing.T) {
	for _, help := range []bool{false, true} {
		cmd, err := newRootCommand()
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		args := []string{"diagnostic", "extended-accessory", "--driver", "z21", "--address", "10", "--aspect", "1", "--dry-run"}
		if help {
			args = append(args, "--help")
		}
		cmd.SetArgs(args)
		err = cmd.Execute()
		if help && (err != nil || !strings.Contains(out.String(), "--dry-run")) || !help && (err == nil || !strings.Contains(err.Error(), "--username is required")) {
			t.Fatal(out.String(), err)
		}
	}
}
