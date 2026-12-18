package cmd

import (
	"errors"
	"fmt"
	"os/exec"

	"github.com/mmmnt/flmnt-cli/v2/internal/apiclient"
	"github.com/mmmnt/flmnt-cli/v2/internal/httpx"
	"github.com/mmmnt/flmnt-cli/v2/internal/setup"
	"github.com/spf13/cobra"
)

var setupCmd = &cobra.Command{
	Use:   "setup",
	Short: "Configure Claude Code integration",
	Long: "Installs the flmnt automation kit: a direct flmnt entry in .mcp.json (use --proxy for the\n" +
		"local-proxy entry instead), the full lifecycle hook map + flmnt MCP tool permissions in\n" +
		".claude/settings.local.json, the slash-command catalog in .claude/commands/, and the nudge/gate\n" +
		"scripts, once per machine, in ~/.flmnt/hooks/ (named there by absolute path; setup removes its own old\n" +
		"copies from .claude/flmnt-hooks/). SessionStart runs `flmnt session-start`, which makes sure the\n" +
		"session's keyframe stream exists and names it; UserPromptSubmit runs `flmnt gate`. Hooks and\n" +
		".mcp.json servers setup did not write are kept. Idempotent — safe to re-run.\n\n" +
		"Against the flmnt node on this machine (a loopback --server-url, no --proxy), setup resolves --project and\n" +
		"opens Claude Code's own credential for that workspace with the keychain's host credential (`flmnt login\n" +
		"--local`), and writes the entry <host>/h/<credential>/mcp?workspace=<project_id> with .mcp.json at mode\n" +
		"0600. It refuses a checkout whose .mcp.json git tracks, before opening anything.\n\n" +
		"For a host you connected to with `flmnt connect`, give its url and no --project: setup opens this\n" +
		"machine's connection for Claude Code through the host's guest connect route and writes only the\n" +
		"flmnt-<host> entry (its credential in the url, .mcp.json mode 0600) and its tool permissions.",
	RunE: func(cmd *cobra.Command, args []string) error {
		serverURL, _ := cmd.Flags().GetString("server-url")
		proxyPort, _ := cmd.Flags().GetInt("proxy-port")
		project, _ := cmd.Flags().GetString("project")
		proxy, _ := cmd.Flags().GetBool("proxy")
		if host, ok, err := recordedHost(serverURL); err != nil {
			return err
		} else if ok {
			return runGuestSetup(cmd, host)
		}
		if project == "" {
			return errors.New(`required flag(s) "project" not set`)
		}

		if err := setup.CheckConfigs(""); err != nil {
			return err
		}

		flmntCmd, err := resolveGateCmd()
		if err != nil {
			return fmt.Errorf("cannot locate flmnt binary: %w", err)
		}

		// A workspace NAME is what a person knows; the id is what the config needs. Resolve the one
		// into the other here rather than asking anybody to look up a UUID — the same resolution
		// `flmnt workspace use` already performs. An id passed straight through still resolves.
		projectID, projectName, err := resolveSetupProject(cmd, project)
		if err != nil {
			return err
		}

		// The doctrine corpus is a DIFFERENT workspace from the one this repo records into, so it gets
		// its own flag and its own resolution. Given, it wires the SessionStart refresh; omitted, this
		// repo has no corpus and gains no refresh.
		corpusProject := ""
		if arg, _ := cmd.Flags().GetString("corpus-project"); arg != "" {
			corpusProject, _, err = resolveSetupProject(cmd, arg)
			if err != nil {
				return err
			}
		}

		// A host's setup gives Claude Code its own per-tool host credential (MR-14), opened before anything is written.
		hostToolCredential, err := openHostToolCredential(cmd, projectID)
		if err != nil {
			return err
		}

		cfg := setup.Config{
			ServerURL:       serverURL,
			ProjectID:       projectID,
			ProjectName:     projectName,
			CorpusProject:   corpusProject,
			ProxyPort:       proxyPort,
			Proxy:           proxy,
			GateCmd:         flmntCmd + " gate",
			SessionStartCmd: flmntCmd + " session-start",
			BriefCmd:        flmntCmd + " brief",
			DeriveCmd:       flmntCmd + " derive --hook",

			HostToolCredential: hostToolCredential,
		}

		if err := setup.Run(cfg); err != nil {
			return err
		}

		out := cmd.OutOrStdout()
		fmt.Fprintf(out, "Setup complete — flmnt automation kit installed.\n")
		fmt.Fprintf(out, "  project                → %s (%s) — this repo records here regardless of the active workspace\n", projectName, projectID)
		if proxy {
			fmt.Fprintf(out, "  .mcp.json              → flmnt-proxy @ http://localhost:%d/mcp (run `flmnt proxy`; other servers preserved)\n", proxyPort)
		} else if hostToolCredential != "" {
			fmt.Fprintf(out, "  .mcp.json              → flmnt, Claude Code's own host credential in the url (mode 0600; other servers preserved)\n")
		} else {
			fmt.Fprintf(out, "  .mcp.json              → flmnt (direct, OAuth on first /mcp; other servers preserved)\n")
		}
		fmt.Fprintf(out, "  hooks (settings.local) → SessionStart·UserPromptSubmit·PreToolUse·PostToolUse·PreCompact·SubagentStop·Stop·SessionEnd (other hooks kept)\n")
		fmt.Fprintf(out, "  session keyframe       → SessionStart runs `flmnt session-start`, UserPromptSubmit runs `flmnt gate`\n")
		fmt.Fprintf(out, "  .claude/commands/      → %d /flmnt-* slash commands\n", setup.CommandCount())
		if scripts, err := setup.HookScriptsDir(); err == nil {
			fmt.Fprintf(out, "  %s → nudge + causal-ref-gate scripts (shared by every checkout)\n", scripts)
		}
		fmt.Fprintf(out, "  permissions            → flmnt MCP tools granted\n")
		if hostToolCredential != "" {
			noteUnignoredMCPJSON(out)
		}
		return nil
	},
}

// resolveSetupProject turns the --project argument (a workspace NAME or an id) into the id written
// to the repo config. Falls back to treating the argument as an id when the workspace list cannot be
// reached, so setup still works offline against a known id.
//
// A host's setup (a loopback --server-url) resolves it through the door's workspaceLookup on this
// machine (CD-8), sending the harness token `flmnt login --local` stored for that server; the lookup's
// refusal passes through.
func resolveSetupProject(cmd *cobra.Command, arg string) (id, name string, err error) {
	if serverURL, _ := cmd.Flags().GetString("server-url"); httpx.IsLoopback(serverURL) {
		return resolveSetupProjectOnThisMachine(cmd, arg)
	}
	client, cerr := newWorkspaceClient(cmd)
	if cerr != nil {
		return arg, arg, nil
	}
	id, name, rerr := resolveWorkspaceID(client, arg)
	if rerr != nil {
		return "", "", rerr
	}
	return id, name, nil
}

func resolveSetupProjectOnThisMachine(cmd *cobra.Command, arg string) (id, name string, err error) {
	c, cerr := newSetupLookupClient(cmd)
	if cerr != nil {
		return arg, arg, nil
	}
	ws, lerr := c.LookupWorkspace(arg)
	if lerr != nil {
		if apiclient.IsUnknownField(lerr, "workspaceLookup") {
			return resolveSetupProjectThroughWorkspaces(cmd, arg)
		}
		if apiclient.IsUnreachable(lerr) || isWrongAnswer(lerr) {
			return arg, arg, nil
		}
		var refusal *apiclient.Refusal
		if errors.As(lerr, &refusal) {
			return "", "", fmt.Errorf("%s: %s; remedy: %s", refusal.Code, refusal.Detail, refusal.Remedy)
		}
		return "", "", lerr
	}
	return ws.ID, ws.Name, nil
}

// resolveSetupProjectThroughWorkspaces resolves the project as `flmnt workspace list` reads it, for a local node whose
// router has no workspaceLookup (the TypeScript edition).
func resolveSetupProjectThroughWorkspaces(cmd *cobra.Command, arg string) (id, name string, err error) {
	client, cerr := newWorkspaceClient(cmd)
	if cerr != nil {
		return "", "", cerr
	}
	return resolveWorkspaceID(client, arg)
}

func resolveGateCmd() (string, error) {
	path, err := exec.LookPath("flmnt")
	if err != nil {
		return "flmnt", nil // fall back to bare name; PATH may differ at hook runtime
	}
	return path, nil
}

// resolveProject picks the flmnt project for derive/brief: the --project flag, else the repo's
// project_id (written by `flmnt setup --project`), else the active workspace.
func resolveProject(cmd *cobra.Command, repoDir string) string {
	flag, _ := cmd.Flags().GetString("project")
	pinned := ""
	if pc, err := setup.LoadProjectConfig(repoDir); err == nil {
		pinned = pc.ProjectID
	}
	resolved := resolveProjectWith(flag, pinned, func(arg string) (string, error) {
		// The hooks resolve a name only against a hosted server: on this machine the flag is taken as
		// given, so a prompt hook sends nothing before it needs to.
		if httpx.IsLoopback(resolveAuthServerURL(cmd)) {
			return "", errNoWorkspaceClient
		}
		client, cerr := newWorkspaceClient(cmd)
		if cerr != nil {
			return "", errNoWorkspaceClient
		}
		id, _, rerr := resolveWorkspaceID(client, arg)
		return id, rerr
	})
	if resolved != "" {
		return resolved
	}
	return resolveActiveWorkspace(cmd)
}

// errNoWorkspaceClient marks resolution as UNAVAILABLE rather than failed — offline, no credentials,
// an expired token. brief and gate run inside hooks and fail quiet, so the caller's own value is
// used rather than the command dying on a lookup it never strictly needed.
var errNoWorkspaceClient = errors.New("workspace client unavailable")

// resolveProjectWith picks the project id from the flag, else the repo's pin. The flag is documented
// as taking a workspace NAME or id, so it is resolved through byName; a name that cannot be resolved
// falls back to the raw value, which is what the server then refuses by name rather than silently
// recording somewhere else.
func resolveProjectWith(flag, pinned string, byName func(string) (string, error)) string {
	if flag != "" {
		if id, err := byName(flag); err == nil && id != "" {
			return id
		}
		return flag
	}
	return pinned
}

func init() {
	setupCmd.Flags().String("server-url", "", "flmnt server URL (required)")
	setupCmd.Flags().String("project", "", "workspace name or id this repo records into (used by brief, derive, gate and record) (required) — except for a host you connected to with `flmnt connect`, which takes none")
	setupCmd.Flags().String("corpus-project", "", "workspace name or id holding a doctrine corpus; given, SessionStart refreshes `flmnt corpus` from it")
	setupCmd.Flags().Bool("proxy", false, "wire the local-proxy entry (run `flmnt proxy`) instead of the direct OAuth entry — for CI / non-OAuth clients")
	setupCmd.Flags().Int("proxy-port", 9876, "Local proxy port (used with --proxy)")
	_ = setupCmd.MarkFlagRequired("server-url")
	// Required, because the fallback it replaces was silent: a repo with no project_id resolved to
	// the machine-wide ACTIVE workspace, so whichever repo you set up last decided where every other
	// repo's sessions were recorded. quorum's sessions were written into howie for a day that way.
	// It is enforced in the run, not by cobra, because a guest's setup takes none (GS-3, 4933b237).
	rootCmd.AddCommand(setupCmd)
}
