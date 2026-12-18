package cmd

import (
	"errors"
	"fmt"

	"github.com/mmmnt/flmnt-cli/v2/internal/apiclient"
	"github.com/mmmnt/flmnt-cli/v2/internal/connect"
	"github.com/mmmnt/flmnt-cli/v2/internal/setup"
	"github.com/spf13/cobra"
)

// guestTool is the declared name of the one tool a guest's setup configures, the name its client id derives from
// (GS-4, 4933b237).
const guestTool = "claude-code"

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
	cmd.SilenceErrors = true
	id, err := identityLoad()
	if err != nil || id.Sub == "" {
		return reportDoorError(cmd, localIdentityRequired())
	}
	for _, flag := range []string{"project", "corpus-project"} {
		if cmd.Flags().Changed(flag) {
			return reportDoorError(cmd, fmt.Errorf("--%s is not taken by a guest's setup: the invite fixes the workspace, so the entry names none (GS-3)", flag))
		}
	}
	if setup.MCPJSONTracked("") {
		return reportDoorError(cmd, errors.New("git tracks .mcp.json here, and a guest's entry carries its connection's credential, so nothing was sent or written\nremedy: `git rm --cached .mcp.json` and add .mcp.json to .gitignore, then run setup again"))
	}
	opened, err := connect.Open(host.ServerURL, connect.Opening{Code: host.Code, Sub: id.Sub, ClientID: id.ClientID(guestTool)})
	if err != nil {
		return reportDoorError(cmd, err)
	}
	if err := setup.WriteGuest("", host.ServerURL, opened.Token); err != nil {
		return reportDoorError(cmd, fmt.Errorf("the connection was opened but its entry was not written (%v); run setup again, which reconnects", err))
	}
	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "Connected to %s as %s (%s).\n", host.ServerURL, id.Sub, guestTool)
	fmt.Fprintf(out, "  .mcp.json → %s, its connection's credential in the url (mode 0600; other servers preserved)\n", setup.GuestEntryName(host.ServerURL))
	fmt.Fprintf(out, "  permissions → mcp__%s__* granted\n", setup.GuestEntryName(host.ServerURL))
	noteUnignoredMCPJSON(out)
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
