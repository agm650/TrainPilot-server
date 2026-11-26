package main

import (
	"github.com/agm650/TrainPilot-server/internal/diagnostic"
	"github.com/spf13/cobra"
)

func newDiagnosticCommand(a *commandContext) *cobra.Command {
	parent := &cobra.Command{Use: "diagnostic", Short: "Diagnose configured signals through the running server"}
	o := diagnostic.Options{}
	cmd := &cobra.Command{
		Use:   "extended-accessory",
		Short: "Resolve an extended address/aspect to a configured signal command",
		Long:  "Use the authenticated signal API, retaining server safety checks. Dry-run reads configuration only; it does not approve a future command. Output is JSON; dispatched does not confirm a physical indication.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return diagnostic.RunServer(cmd.Context(), a.client, o, cmd.OutOrStdout())
		},
	}
	cmd.Flags().StringVar(&o.Driver, "driver", "", "expected server driver: z21, dccex or simulator (required)")
	cmd.Flags().IntVar(&o.Address, "address", 0, "configured logical extended address 1..2040 (required)")
	cmd.Flags().IntVar(&o.Aspect, "aspect", -1, "configured numeric aspect 0..255; DCC-EX 0..31 (required)")
	cmd.Flags().BoolVar(&o.DryRun, "dry-run", false, "read configuration and encode without sending an aspect command")
	cmd.Flags().DurationVar(&o.Timeout, "timeout", diagnostic.DefaultTimeout, "positive API diagnostic timeout, after authentication")
	parent.AddCommand(cmd)
	return parent
}
