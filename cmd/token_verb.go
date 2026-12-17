package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/mmmnt/flmnt-cli/v2/internal/door"
	"github.com/mmmnt/flmnt-cli/v2/internal/identity"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// appClient is the one client `flmnt token` mints for: the flmnt app (O-4 path 6, flmnt decision ac216ce8).
const appClient = "flmnt-app"

var (
	// tokenHostCredential reads the master from this machine's keychain; it never leaves this process.
	tokenHostCredential = identity.HostCredential
	// stdoutIsTerminal says whether the command's stdout is a terminal, where a token would land in scrollback.
	stdoutIsTerminal = func(cmd *cobra.Command) bool {
		f, ok := cmd.OutOrStdout().(*os.File)
		return ok && term.IsTerminal(int(f.Fd()))
	}
)

var tokenCmd = &cobra.Command{
	Use:   "token",
	Short: "Mint a 60-second connection token for the flmnt app (git-credential style: request on stdin, token on stdout)",
	Long: "Reads a request on stdin, one key=value per line, ending at a blank line or at the end of input:\n\n" +
		"  client=flmnt-app                       required; no other client is minted for\n" +
		"  workspace=<workspace id>               a token for that workspace, or\n" +
		"  level=node                             the node-level token (node:host), naming no workspace\n\n" +
		"and writes `token=<connection token>` on stdout: a token core signs for sixty seconds, for the app's own\n" +
		"client id. The host credential it is minted with never leaves the CLI. The verb refuses to write when\n" +
		"stdout is a terminal, and it has no flags.",
	Args:          cobra.NoArgs,
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, _ []string) error {
		err := runTokenVerb(cmd)
		if err != nil {
			fmt.Fprintln(cmd.ErrOrStderr(), "flmnt token:", err)
		}
		return err
	},
}

func runTokenVerb(cmd *cobra.Command) error {
	if stdoutIsTerminal(cmd) {
		return errors.New("stdout is a terminal, so no token was minted; this verb answers a program, e.g. `… | flmnt token | app`")
	}
	req, err := readTokenRequest(cmd.InOrStdin())
	if err != nil {
		return err
	}
	cred, err := tokenHostCredential()
	if err != nil {
		return err
	}
	auth := door.Auth{Credential: cred, Host: doorHost(cmd), Client: appClient, Workspace: req.workspace, NodeLevel: req.node}
	client, err := door.NewAuthenticated(resolveDoorEndpoint(cmd), auth)
	if err != nil {
		return err
	}
	token, err := client.IssueToken()
	if err != nil {
		// whatever the door said, the master is never printed
		return errors.New(strings.ReplaceAll(err.Error(), cred, "<host credential>"))
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "token=%s\n", token)
	return err
}

type tokenRequest struct {
	workspace string
	node      bool
}

// readTokenRequest reads key=value lines up to a blank line or the end of input. client must be flmnt-app, and
// exactly one of workspace=<id> and level=node is given; any other key, or a line that is no pair, is refused.
func readTokenRequest(in io.Reader) (tokenRequest, error) {
	seen := map[string]string{}
	scanner := bufio.NewScanner(in)
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		if line == "" {
			break
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return tokenRequest{}, fmt.Errorf("the request line %q is not key=value", line)
		}
		switch key {
		case "client", "workspace", "level":
		default:
			return tokenRequest{}, fmt.Errorf("the request names %q, which is none of client, workspace and level", key)
		}
		if _, dup := seen[key]; dup {
			return tokenRequest{}, fmt.Errorf("the request names %s twice", key)
		}
		seen[key] = value
	}
	if err := scanner.Err(); err != nil {
		return tokenRequest{}, err
	}
	if seen["client"] != appClient {
		return tokenRequest{}, fmt.Errorf("the request must name client=%s; this verb mints for the app alone", appClient)
	}
	workspace, hasWorkspace := seen["workspace"]
	level, hasLevel := seen["level"]
	switch {
	case hasWorkspace && hasLevel:
		return tokenRequest{}, errors.New("the request names both a workspace and level=node; name one")
	case hasLevel && level == "node":
		return tokenRequest{node: true}, nil
	case hasLevel:
		return tokenRequest{}, fmt.Errorf("level=%s is not a level; the one level is node", level)
	case hasWorkspace && uuidShape.MatchString(workspace):
		return tokenRequest{workspace: workspace}, nil
	case hasWorkspace:
		return tokenRequest{}, fmt.Errorf("workspace=%s is not a workspace id", workspace)
	}
	return tokenRequest{}, errors.New("the request names neither workspace=<id> nor level=node")
}

func init() {
	rootCmd.AddCommand(tokenCmd)
}
