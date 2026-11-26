package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/agm650/TrainPilot-server/internal/diagnostic"
)

func diagnosticCommand(ctx context.Context, args []string, out, stderr io.Writer) error {
	if len(args) == 0 || args[0] != "extended-accessory" {
		return errors.New("usage: dccd diagnostic extended-accessory --driver z21|dccex|simulator --address N --aspect N [--station-address host:port] [--dry-run] [--timeout 5s]")
	}
	o := diagnostic.Options{}
	fs := flag.NewFlagSet("diagnostic extended-accessory", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Standalone bench diagnostic. Stop TrainPilot-server before real sends. Never enables real track power.")
		fs.PrintDefaults()
	}
	fs.StringVar(&o.Driver, "driver", "", "station driver: z21, dccex or simulator (required)")
	fs.IntVar(&o.Address, "address", 0, "logical extended address 1..2040 (required)")
	fs.IntVar(&o.Aspect, "aspect", -1, "numeric aspect 0..255; DCC-EX 0..31 (required)")
	fs.StringVar(&o.StationAddress, "station-address", "", "explicit host:port; required for real z21/DCC-EX sends")
	fs.BoolVar(&o.DryRun, "dry-run", false, "encode only, without opening a connection")
	fs.DurationVar(&o.Timeout, "timeout", diagnostic.DefaultTimeout, "positive discovery/dispatch timeout")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %v", fs.Args())
	}
	return diagnostic.RunStandalone(ctx, o, out)
}
