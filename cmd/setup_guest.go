package cmd

import (
	"fmt"

	"github.com/mmmnt/flmnt-cli/v2/internal/apiclient"
	"github.com/mmmnt/flmnt-cli/v2/internal/connect"
	"github.com/spf13/cobra"
)

// recordedHost is the host `flmnt connect` recorded for serverURL: a guest's setup is a setup whose url is a
// host this machine connected to (GS-2, 4933b237). Any other url keeps setup as it was.
func recordedHost(serverURL string) (connect.Host, bool, error) {
	origin, err := connect.Origin(serverURL)
	if err != nil {
		return connect.Host{}, false, nil
	}
	return connect.Find(origin)
}

// runGuestSetup is `flmnt setup` for a host this machine connected to (GQ-9; FLMNT-SPEC-SRV-012's CLI side).
func runGuestSetup(cmd *cobra.Command, host connect.Host) error {
	id, err := identityLoad()
	if err != nil || id.Sub == "" {
		return reportDoorError(cmd, localIdentityRequired())
	}
	for _, flag := range []string{"project", "corpus-project"} {
		if cmd.Flags().Changed(flag) {
			return fmt.Errorf("--%s is not taken by a guest's setup: the invite fixes the workspace, so the entry names none (GS-3)", flag)
		}
	}
	return nil
}

func localIdentityRequired() *apiclient.Refusal {
	return &apiclient.Refusal{
		Message: "LOCAL_IDENTITY_REQUIRED",
		Code:    "LOCAL_IDENTITY_REQUIRED",
		Detail:  "this machine has no local identity to connect as",
		Remedy:  "run `flmnt login --local` first",
		Status:  422,
		Context: "Provenance",
		Details: map[string]any{},
	}
}
