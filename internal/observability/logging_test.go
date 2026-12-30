package observability

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/agm650/TrainPilot-server/internal/logfile"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDiagnosticLoggingRedactsCredentials(t *testing.T) {
	var sink bytes.Buffer
	log := NewDiagnosticLog(&sink, "json", slog.LevelDebug)
	const secret = "sentinel-sensitive-value"
	log.Logger.Info("safe event",
		"accessToken", secret, "refresh_token", secret, "password", secret,
		"hash", secret, "authorization", secret, "dsn", secret,
		"connectionString", secret, "error", errors.New(secret),
		"request", map[string]string{"password": secret},
		"occupied_addresses", []int{1, 2})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := log.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sink.String(), secret) {
		t.Fatal("credential was written to diagnostic log")
	}
	var record map[string]any
	if err := json.Unmarshal(sink.Bytes(), &record); err != nil {
		t.Fatal(err)
	}
	if record["msg"] != "safe event" || record["error"] != "details_redacted" || record["commit"] == nil {
		t.Fatal("missing diagnostic fields")
	}
	instant, err := time.Parse(time.RFC3339Nano, record["time"].(string))
	if err != nil || instant.Location() != time.UTC {
		t.Fatalf("timestamp not UTC: %v", err)
	}
	if len(record["occupied_addresses"].([]any)) != 2 {
		t.Fatal("feedback addresses were lost")
	}
}

type failingDiagnosticSink struct{}

func (failingDiagnosticSink) Write([]byte) (int, error) {
	return 0, errors.New("injected sink failure")
}

func TestDiagnosticLogSinkErrorsAreObservable(t *testing.T) {
	log := NewDiagnosticLog(failingDiagnosticSink{}, "text", slog.LevelInfo)
	log.Logger.Info("event")
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := log.Close(ctx); err != nil {
		t.Fatal(err)
	}
	m := New("")
	m.RegisterDiagnosticLog(log, "server")
	recorder := httptest.NewRecorder()
	m.Handler().ServeHTTP(recorder, httptest.NewRequest("GET", "/metrics", nil))
	if !strings.Contains(recorder.Body.String(), "trainpilot_diagnostic_log_write_errors_total{sink=\"server\"} 1") {
		t.Fatal("write error counter missing")
	}
}

func TestDiagnosticLoggingFollowsFileRotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.log")
	writer, err := logfile.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	log := NewDiagnosticLog(writer, "text", slog.LevelInfo)
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = log.Close(ctx)
	}()
	log.Logger.Info("before rotation")
	deadline := time.Now().Add(time.Second)
	for {
		data, err := os.ReadFile(path)
		if err == nil && strings.Contains(string(data), "before rotation") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("first record did not arrive")
		}
		time.Sleep(time.Millisecond)
	}
	if err := os.Rename(path, path+".1"); err != nil {
		t.Fatal(err)
	}
	if err := writer.Reopen(); err != nil {
		t.Fatal(err)
	}
	log.Logger.Info("after rotation")
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := log.Close(ctx); err != nil {
		t.Fatal(err)
	}
	old, err := os.ReadFile(path + ".1")
	if err != nil {
		t.Fatal(err)
	}
	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(old), "after rotation") || !strings.Contains(string(current), "after rotation") {
		t.Fatal("logger did not follow reopened file")
	}
}
