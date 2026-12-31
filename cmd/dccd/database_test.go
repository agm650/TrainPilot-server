package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/agm650/TrainPilot-server/internal/datatransfer"
	"github.com/agm650/TrainPilot-server/internal/store"
)

func TestDatabaseTransferCLIProducesReviewableReportWithoutHardware(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "source.db")
	cfg := filepath.Join(root, "source.json")
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SeedDemo(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string]any{"database": map[string]string{"path": path}, "station": map[string]string{"driver": "dccex", "address": "192.0.2.1"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, data, 0o600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "target")
	var output bytes.Buffer
	if err := databaseCommand(context.Background(), []string{"transfer", "--config", cfg, "--destination", target, "--dry-run"}, &output); err != nil {
		t.Fatal(err)
	}
	var report datatransfer.Report
	if err := json.Unmarshal(output.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if !report.DryRun || report.Tables["locomotives"] != 2 {
		t.Fatal(report)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("dry run created destination", err)
	}
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	output.Reset()
	if err := databaseCommand(context.Background(), []string{"transfer", "--config", cfg, "--destination", target}, &output); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(output.Bytes(), &report); err != nil || report.DryRun {
		t.Fatal(report, err)
	}
	if _, err := os.Stat(filepath.Join(target, "config.json")); err != nil {
		t.Fatal(err)
	}
}

func TestDatabaseTransferCLIRejectsIncompleteArguments(t *testing.T) {
	for _, args := range [][]string{nil, {"invalid"}, {"transfer"}, {"transfer", "unexpected"}} {
		if err := databaseCommand(context.Background(), args, &bytes.Buffer{}); err == nil {
			t.Fatal("arguments accepted", args)
		}
	}
}
