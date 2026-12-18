package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"

	"github.com/mmmnt/flmnt-cli/v2/internal/apiclient"
	"github.com/mmmnt/flmnt-cli/v2/internal/door"
	"github.com/mmmnt/flmnt-cli/v2/internal/env"
	"github.com/mmmnt/flmnt-cli/v2/internal/httpx"
	"github.com/mmmnt/flmnt-cli/v2/internal/identity"
	"github.com/mmmnt/flmnt-cli/v2/internal/setup"
	"github.com/spf13/cobra"
)

// The door verbs (EXT-05 over FLMNT-SPEC-SRV-005) share one way of reaching the door and one way of
// saying how it answered: an answer or an Absence on stdout, exit 0; a refusal on stderr as
// `CODE: detail` and `remedy: …`, exit 1 (the founder's coordinator, 084f832d: CL-3, CL-4). With --json the
// answer is the door's object unchanged, and a refusal is its extensions object, still on stderr.

// errReported is returned once a door verb has said what went wrong itself: cobra prints nothing more,
// and the process exits 1.
var errReported = errors.New("reported")

// resolveDoorEndpoint is the router's GraphQL endpoint for the door verbs: --graphql-endpoint, the
// environment, the checkout's `.flmnt.json local_graphql_endpoint`, else where the composition publishes
// it. These verbs make no MCP discovery call: the door is this machine's, and loopback only.
func resolveDoorEndpoint(cmd *cobra.Command) string {
	if v, _ := cmd.Flags().GetString("graphql-endpoint"); v != "" {
		return v
	}
	if v := firstNonEmpty(env.Get("GRAPHQL_ENDPOINT"), envOr("FILAMENT_GRAPHQL_ENDPOINT", "")); v != "" {
		return v
	}
	if pc, err := setup.LoadProjectConfig(""); err == nil && pc.LocalGraphQLEndpoint != "" {
		return pc.LocalGraphQLEndpoint
	}
	return door.DefaultEndpoint
}

var newDoorClient = func(cmd *cobra.Command) (*door.Client, error) {
	cred, err := identity.HostCredential()
	if err != nil {
		return nil, err
	}
	return door.NewAuthenticated(resolveDoorEndpoint(cmd), door.Auth{Credential: cred, Host: doorHost(cmd), Workspace: tokenWorkspace(cmd)})
}

// newSetupLookupClient is the client host `setup` resolves --project through: node-level, with the keychain's host
// credential, as the workspace verbs' (MR-14, FW-2; FLMNT-ADR-011 as amended 2026-12-12). It never sends the token
// `flmnt login --local` once stored: a node serves no OAuth discovery and its MCP admits only /h/<credential> (D2,
// the v2.4.0 release candidate).
var newSetupLookupClient = func(cmd *cobra.Command) (*door.Client, error) { return newNodeDoorClient(cmd) }

// doorHost is the loopback host:port the CLI's host url is addressed to: the loopback server's, else the MCP's
// published 127.0.0.1:8000. A credential resolves from anywhere (rule 2); a loopback Host keeps the request clear of
// rule 3's markers.
func doorHost(cmd *cobra.Command) string {
	if u, err := url.Parse(resolveAuthServerURL(cmd)); err == nil && u.Host != "" && httpx.IsLoopback(u.String()) {
		return u.Host
	}
	return "127.0.0.1:8000"
}

// uuidShape is a workspace id (HA-2, 165cbdce): a value shaped so is the id, anything else a name.
var uuidShape = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// tokenWorkspace is the workspace the connection token's url names: --workspace when it is an id, else the
// checkout's project_id, else none (refused before anything is sent).
func tokenWorkspace(cmd *cobra.Command) string {
	if f := cmd.Flags().Lookup("workspace"); f != nil && uuidShape.MatchString(f.Value.String()) {
		return f.Value.String()
	}
	if pc, err := setup.LoadProjectConfig(""); err == nil && uuidShape.MatchString(pc.ProjectID) {
		return pc.ProjectID
	}
	return ""
}

// doorCommand marks a door verb: its errors are rendered by the verb, and it takes --json,
// --graphql-endpoint and --server-url.
func doorCommand(c *cobra.Command) *cobra.Command {
	c.SilenceErrors = true
	c.Flags().Bool("json", false, "print the door's answer as JSON (a refusal: its extensions object, on stderr)")
	c.Flags().String("graphql-endpoint", "", "the router's GraphQL endpoint on this machine (default: .flmnt.json local_graphql_endpoint, else "+door.DefaultEndpoint+")")
	c.Flags().String("server-url", "", "the loopback server whose harness token (`flmnt login --local`) is sent (default: the login)")
	return c
}

func wantsJSON(cmd *cobra.Command) bool {
	v, _ := cmd.Flags().GetBool("json")
	return v
}

func printJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// refusalObject is a refusal's extensions, key for key (FLMNT-ADR-003 §1).
func refusalObject(r *apiclient.Refusal) map[string]any {
	details := r.Details
	if details == nil {
		details = map[string]any{}
	}
	return map[string]any{
		"code":    r.Code,
		"detail":  r.Detail,
		"remedy":  r.Remedy,
		"status":  r.Status,
		"context": r.Context,
		"details": details,
	}
}

// reportDoorError says err on stderr and returns errReported, so the process exits 1.
func reportDoorError(cmd *cobra.Command, err error) error {
	w := cmd.ErrOrStderr()
	var refusal *apiclient.Refusal
	switch {
	case errors.As(err, &refusal):
		if wantsJSON(cmd) {
			_ = printJSON(w, refusalObject(refusal))
		} else {
			fmt.Fprintf(w, "%s: %s\n", refusal.Code, firstNonEmpty(refusal.Detail, refusal.Message))
			if refusal.Remedy != "" {
				fmt.Fprintf(w, "remedy: %s\n", refusal.Remedy)
			}
		}
	case apiclient.IsUnreachable(err) || isWrongAnswer(err):
		var line bytesLine
		reportNotConnected(&line, err)
		if wantsJSON(cmd) {
			_ = printJSON(w, map[string]any{"code": "FLMNT_NOT_CONNECTED", "detail": line.String()})
		} else {
			fmt.Fprint(w, line.String())
		}
	case errors.Is(err, door.ErrNoWorkspace):
		err = fmt.Errorf("%w: %s", err, noWorkspaceRemedy(cmd))
		fallthrough
	default:
		if wantsJSON(cmd) {
			_ = printJSON(w, map[string]any{"error": err.Error()})
		} else {
			fmt.Fprintf(w, "Error: %s\n", err)
		}
	}
	return errReported
}

func isWrongAnswer(err error) bool {
	_, ok := apiclient.AnsweredWrongly(err)
	return ok
}

type bytesLine struct{ b []byte }

func (l *bytesLine) Write(p []byte) (int, error) { l.b = append(l.b, p...); return len(p), nil }
func (l *bytesLine) String() string              { return string(l.b) }

// doorWorkspace resolves --workspace (or, when allowDefault, the checkout's .flmnt.json project_id, then
// the active workspace) through workspaceLookup (CD-8), so an id and a name are refused alike. With
// nothing to resolve it refuses before any call.
func doorWorkspace(cmd *cobra.Command, c *door.Client, allowDefault bool) (door.Workspace, error) {
	arg, _ := cmd.Flags().GetString("workspace")
	if arg == "" && allowDefault {
		if pc, err := setup.LoadProjectConfig(""); err == nil {
			arg = pc.ProjectID
		}
	}
	if arg == "" {
		hint := "pass --workspace <name or id>"
		if allowDefault {
			hint += ", or declare project_id in .flmnt.json"
		}
		return door.Workspace{}, fmt.Errorf("no workspace named: %s", hint)
	}
	ws := door.Workspace{ID: arg, Name: arg}
	if !uuidShape.MatchString(arg) {
		var err error
		if ws, err = c.LookupWorkspace(arg); err != nil {
			return ws, err
		}
	}
	c.UseWorkspace(ws.ID)
	return ws, nil
}

// noWorkspaceRemedy names how to give cmd a workspace with the flags it has: --workspace where it takes one, and
// always the checkout's project_id (D3, the v2.4.0 release candidate: `connection list` named a --workspace it lacked).
func noWorkspaceRemedy(cmd *cobra.Command) string {
	declare := "declare project_id in .flmnt.json (`flmnt setup --project <name or id>`)"
	if cmd.Flags().Lookup("workspace") != nil {
		return "pass --workspace <name or id>, or " + declare
	}
	return declare
}
