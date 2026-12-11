package cmd

import (
	"fmt"

	"github.com/mmmnt/flmnt-cli/v2/internal/apiclient"
	"github.com/mmmnt/flmnt-cli/v2/internal/connect"
	"github.com/spf13/cobra"
)

var connectRecord = connect.Record

// connectCmd is the guest's step toward another person's flmnt (PRD §6.2, §7.5): it records the host's
// origin and the code the host gave, for `flmnt setup` to open the connection with. It is a CLI step, not a
// command, and makes no network call; a machine with no local identity is refused LOCAL_IDENTITY_REQUIRED
// first (the founder, CL-6). The url is kept as its origin, and refused if it is anything else or plain http
// to another machine (GS-1, 4933b237). The guest's `setup --server-url <origin>` then opens the connection
// through the host's guest connect route, POST <origin>/connect (FLMNT-SPEC-SRV-012; GQ-9).
var connectCmd = &cobra.Command{
	Use:           "connect --server-url <the host's url> --code <code>",
	Short:         "Record another person's flmnt and the code they gave you, for flmnt setup",
	Args:          cobra.NoArgs,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		serverURL, _ := cmd.Flags().GetString("server-url")
		code, _ := cmd.Flags().GetString("code")
		if serverURL == "" || code == "" {
			return reportDoorError(cmd, fmt.Errorf("--server-url <the host's url> and --code <code> are both required"))
		}
		id, err := identityLoad()
		if err != nil || id.Sub == "" {
			return reportDoorError(cmd, &apiclient.Refusal{
				Message: "LOCAL_IDENTITY_REQUIRED",
				Code:    "LOCAL_IDENTITY_REQUIRED",
				Detail:  "this machine has no local identity to connect as",
				Remedy:  "run `flmnt login --local` first",
				Status:  422,
				Context: "Provenance",
				Details: map[string]any{},
			})
		}
		origin, err := connect.Origin(serverURL)
		if err != nil {
			return reportDoorError(cmd, err)
		}
		if err := connectRecord(connect.Host{ServerURL: origin, Code: code}); err != nil {
			return reportDoorError(cmd, fmt.Errorf("recording the host: %w", err))
		}
		path, _ := connect.Path()
		out := cmd.OutOrStdout()
		fmt.Fprintf(out, "Recorded %s for %s, in %s (mode 0600).\n", origin, id.Sub, path)
		fmt.Fprintf(out, "Next: `flmnt setup --server-url %s` opens the connection with this code; nothing was sent.\n", origin)
		return nil
	},
}

func init() {
	connectCmd.Flags().String("server-url", "", "the host's url (required)")
	connectCmd.Flags().String("code", "", "the code the host gave you (required)")
	rootCmd.AddCommand(connectCmd)
}
