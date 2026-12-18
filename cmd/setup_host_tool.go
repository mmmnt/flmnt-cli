package cmd

import (
	"errors"
	"fmt"
	"io"

	"github.com/mmmnt/flmnt-cli/v2/internal/apiclient"
	"github.com/mmmnt/flmnt-cli/v2/internal/door"
	"github.com/mmmnt/flmnt-cli/v2/internal/httpx"
	"github.com/mmmnt/flmnt-cli/v2/internal/identity"
	"github.com/mmmnt/flmnt-cli/v2/internal/setup"
	"github.com/spf13/cobra"
)

// hostTool is the tool a host's setup configures: the .mcp.json it writes is Claude Code's.
const hostTool = "claude-code"

// newHostToolClient is the door client host setup opens the tool's credential through: authenticated with the
// keychain's host credential (HA-1), node-level (MR-14, FW-2): openHostConnection names the workspace as its argument
// and asks node:host alone (D2, the v2.4.0 release candidate).
var newHostToolClient = func(cmd *cobra.Command, workspace string) (*door.Client, error) {
	cred, err := identity.HostCredential()
	if err != nil {
		return nil, err
	}
	return door.NewAuthenticated(resolveDoorEndpoint(cmd), door.Auth{Credential: cred, Host: doorHost(cmd), NodeLevel: true})
}

// openHostToolCredential opens Claude Code's per-tool host credential in projectID when the setup is a host's on this
// machine (a loopback --server-url, not --proxy), so the entry it writes carries its own credential rather than the
// master (MR-14; FLMNT-ADR-011 as amended 2026-12-12; FLMNT-SPEC-PRV-016). A hosted or proxy setup opens nothing and
// answers "". A checkout whose .mcp.json git tracks is refused before anything is opened (GS-5).
func openHostToolCredential(cmd *cobra.Command, projectID string) (string, error) {
	serverURL, _ := cmd.Flags().GetString("server-url")
	proxy, _ := cmd.Flags().GetBool("proxy")
	if !httpx.IsLoopback(serverURL) || proxy {
		return "", nil
	}
	if setup.MCPJSONTracked("") {
		return "", errors.New("this checkout's .mcp.json is tracked by git, and the entry setup writes carries this tool's host credential: untrack it (git rm --cached .mcp.json) and add it to .gitignore, then run setup again")
	}
	c, err := newHostToolClient(cmd, projectID)
	if err != nil {
		return "", err
	}
	opened, err := c.OpenHostConnection(hostTool, projectID)
	if err != nil {
		var refusal *apiclient.Refusal
		if errors.As(err, &refusal) {
			return "", fmt.Errorf("%s: %s; remedy: %s", refusal.Code, refusal.Detail, refusal.Remedy)
		}
		return "", err
	}
	return opened.Token, nil
}

// noteUnignoredMCPJSON says, in one line, when the checkout's .mcp.json, which now carries a credential, is covered by
// no ignore rule: setup never edits the person's ignore files, so it names the remedy (v2.4.1).
func noteUnignoredMCPJSON(w io.Writer) {
	if setup.MCPJSONUnignored("") {
		fmt.Fprintln(w, "  note: .mcp.json holds a credential and no ignore rule covers it; add .mcp.json to .gitignore (or .git/info/exclude) so it is never committed")
	}
}
