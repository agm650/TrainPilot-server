package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"strings"
	"testing"

	"github.com/agm650/TrainPilot-server/internal/diagnostic"
)

func TestDiagnosticCommandDryRunAndSimulator(t *testing.T) {
	for _, driver := range []string{"z21", "dccex", "simulator"} {
		args := []string{"extended-accessory", "--driver", driver, "--address", "10", "--aspect", "1"}
		if driver != "simulator" {
			args = append(args, "--dry-run")
		}
		var out bytes.Buffer
		if err := diagnosticCommand(context.Background(), args, &out, io.Discard); err != nil {
			t.Fatal(driver, err)
		}
		var record diagnostic.Record
		if err := json.Unmarshal(out.Bytes(), &record); err != nil {
			t.Fatal(err)
		}
		if record.Driver != driver || record.Address != 10 || record.Aspect != 1 || record.PhysicalState != "unknown" {
			t.Fatal(record)
		}
		if driver == "simulator" && record.Result != "dispatched" || driver != "simulator" && record.Result != "dry_run" {
			t.Fatal(record)
		}
	}
}

func TestDiagnosticCommandArgumentsAndHelp(t *testing.T) {
	for _, args := range [][]string{
		nil,
		{"other"},
		{"extended-accessory", "--driver", "z21", "--address", "10", "--dry-run"},
		{"extended-accessory", "--driver", "z21", "--address", "10", "--aspect", "1", "--dry-run", "extra"},
		{"extended-accessory", "--driver", "z21", "--address", "10", "--aspect", "1", "--timeout", "0s", "--dry-run"},
	} {
		if err := diagnosticCommand(context.Background(), args, io.Discard, io.Discard); err == nil {
			t.Fatal("invalid arguments accepted", args)
		}
	}
	var help bytes.Buffer
	err := diagnosticCommand(context.Background(), []string{"extended-accessory", "--help"}, io.Discard, &help)
	if !errors.Is(err, flag.ErrHelp) || !strings.Contains(help.String(), "Stop TrainPilot-server") || !strings.Contains(help.String(), "-dry-run") {
		t.Fatal(help.String(), err)
	}
}
