package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/agm650/TrainPilot-server/internal/client"
	"github.com/agm650/TrainPilot-server/internal/maintenance"
	"github.com/spf13/cobra"
)

func newMaintenanceCommand(app *commandContext) *cobra.Command {
	root := &cobra.Command{Use: "maintenance", Short: "Inspect or apply server retention maintenance (administrator)"}
	var types []string
	var older string
	var apply, dry bool
	var timeout time.Duration
	purge := &cobra.Command{
		Use: "purge", Short: "Purge eligible SQLite history; defaults to a diagnostic",
		Args: cobra.NoArgs,
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			if apply && dry {
				return errors.New("--apply and --dry-run are mutually exclusive")
			}
			if timeout <= 0 {
				return errors.New("--timeout must be positive")
			}
			for _, kind := range types {
				if kind != strings.TrimSpace(kind) {
					return maintenance.ErrInvalidRequest
				}
			}
			_, err := (maintenance.Request{Types: types, OlderThan: older, Apply: apply}).Categories()
			if err != nil {
				return err
			}
			return app.initialize(cmd.Context())
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			app.client.HTTP.Timeout = timeout
			var report maintenance.Report
			_, err := app.client.Do(cmd.Context(), http.MethodPost, "/api/v1/maintenance/purge", maintenance.Request{Types: types, OlderThan: older, Apply: apply}, &report)
			if err != nil {
				var failure *client.HTTPError
				if errors.As(err, &failure) {
					var body struct {
						Report *maintenance.Report `json:"report"`
					}
					if json.Unmarshal([]byte(failure.Body), &body) == nil && body.Report != nil {
						if e := json.NewEncoder(cmd.OutOrStdout()).Encode(body.Report); e != nil {
							return e
						}
					}
				}
				return err
			}
			if err = json.NewEncoder(cmd.OutOrStdout()).Encode(report); err != nil {
				return err
			}
			if !report.Complete {
				return fmt.Errorf("maintenance returned an incomplete report")
			}
			return nil
		},
	}
	purge.Flags().StringSliceVar(&types, "type", []string{"all"}, "categories: audit,sessions,leases or all")
	purge.Flags().StringVar(&older, "older-than", "", "retention override for this invocation (e.g. 7d, 24h); defaults to server policy")
	purge.Flags().BoolVar(&apply, "apply", false, "apply eligible deletions after a verified pre-purge backup")
	purge.Flags().BoolVar(&dry, "dry-run", false, "diagnose without deleting data (default)")
	purge.Flags().DurationVar(&timeout, "timeout", 3*time.Minute, "client request timeout")
	root.AddCommand(purge)
	return root
}
