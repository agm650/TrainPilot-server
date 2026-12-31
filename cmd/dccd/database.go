package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"

	"github.com/agm650/TrainPilot-server/internal/datatransfer"
	transfersqlite "github.com/agm650/TrainPilot-server/internal/datatransfer/sqlite"
)

func databaseCommand(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 || args[0] != "transfer" {
		return errors.New("usage: dccd database transfer --config source.json --destination empty-directory [--dry-run]")
	}
	fs := flag.NewFlagSet("database transfer", flag.ContinueOnError)
	cfg := fs.String("config", "", "configuration of the stopped source installation")
	destination := fs.String("destination", "", "empty or absent replacement installation directory")
	dryRun := fs.Bool("dry-run", false, "validate the complete transfer without publishing a destination")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("unexpected database transfer arguments")
	}
	report, err := datatransfer.Run(ctx, datatransfer.Options{ConfigPath: *cfg, Destination: *destination, DryRun: *dryRun}, transfersqlite.Open)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(report)
}
