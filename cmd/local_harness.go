package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/mmmnt/flmnt-cli/v2/internal/harness"
	"github.com/mmmnt/flmnt-cli/v2/internal/identity"
	"github.com/mmmnt/flmnt-cli/v2/internal/setup"
	"github.com/spf13/cobra"
)

// runCompose runs one docker compose call on this checkout's stack, with every store's data under the
// node's volumes path.
func runCompose(cmd *cobra.Command, args []string) error {
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	pc, err := setup.LoadProjectConfig(dir)
	if errors.Is(err, os.ErrNotExist) {
		pc = &setup.ProjectConfig{}
	} else if err != nil {
		return err
	}
	volumes, err := harness.VolumesPath(pc)
	if err != nil {
		return err
	}
	exports, err := harness.ExportsPath(pc, dir)
	if err != nil {
		return err
	}
	if len(args) > 0 && args[0] == "up" {
		if err := fetchPinnedBaseline(); err != nil {
			return err
		}
	}
	if err := harness.VerifyBaseline(); err != nil {
		return err
	}
	if len(args) > 0 && args[0] == "up" {
		if err := requireLocalLogin(); err != nil {
			return err
		}
		if err := preflightDocker(); err != nil {
			return err
		}
	}
	argv, err := harness.ComposeArgs(dir, pc, args)
	if err != nil {
		return err
	}
	ring, err := identity.OpenRing()
	if err != nil {
		return err
	}
	secrets, err := harness.EnsureNodeSecrets(ring)
	if err != nil {
		return err
	}
	if err := harness.WriteCertificates(volumes, secrets); err != nil {
		return err
	}
	if err := harness.MakeDataDirs(volumes); err != nil {
		return err
	}
	if err := harness.WriteRouterFiles(volumes); err != nil {
		return err
	}
	// the node's local identity, of which core reads the sub (CP-7, CP-16), and the host credential's hash (MR-12),
	// when this machine holds them
	if id, err := identity.Load(); err == nil {
		if secrets.Values["flmnt-local-identity"], err = harness.LocalIdentityJSON(id.Sub, id.CreatedAt); err != nil {
			return err
		}
	}
	if cred, err := identity.HostCredential(); err == nil {
		secrets.Values["flmnt-host-credential"] = harness.HostCredentialHash(cred)
	}
	env := append(os.Environ(), "FLMNT_VOLUMES="+volumes, "FLMNT_VOLUMES_PATH="+volumes)
	// the person's exports folder, which the release binds read-write into core alone and requires on every render
	// (FLMNT-ADR-013 amendment of 2026-12-17, X1, X2)
	env = append(env, "FLMNT_EXPORTS_PATH="+exports)
	// flmnt's own services and the secrets holder run as the node user, numeric (ADR-013 P3, CP-13), and the holder's
	// volumes belong to that user (SL-1 as amended, option B, flmnt decision 228bdd51): this person's own ids, unless
	// the environment already declares them. Root is refused by N5, which allows no user 0.
	if os.Getenv("FLMNT_UID") == "" {
		env = append(env, "FLMNT_UID="+strconv.Itoa(os.Getuid()))
	}
	if os.Getenv("FLMNT_GID") == "" {
		env = append(env, "FLMNT_GID="+strconv.Itoa(os.Getgid()))
	}
	// the node's secrets go to this compose process alone, from the keychain, on every call (ADR-013 SL-1)
	env = append(env, secrets.Env()...)
	if len(args) > 0 && args[0] == "up" {
		if err := judgeStack(dir, pc, volumes, exports, env); err != nil {
			return err
		}
		// made after the stack is judged, so a refused stack leaves nothing behind; compose never makes it (X1, X2)
		if err := harness.MakeExportsDir(exports); err != nil {
			return err
		}
	}
	c := exec.Command("docker", argv...)
	c.Dir = dir
	// A checkout's compose files read FLMNT_VOLUMES; flmnt's own compose.yaml reads FLMNT_VOLUMES_PATH.
	c.Env = env
	c.Stdin, c.Stdout, c.Stderr = cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr()
	if err := c.Run(); err != nil {
		if len(args) > 0 && args[0] == "up" {
			return notHealthy(dir, pc, env, err)
		}
		return err
	}
	return nil
}

var localUpCmd = &cobra.Command{
	Use:   "up",
	Short: "Start the local flmnt node",
	Long: "Starts the local node: flmnt's baseline harness with the checkout's compose_files (.flmnt.json)\n" +
		"stacked on it in order, every store's data kept under the node's volumes path (volumes_path in\n" +
		".flmnt.json, default ~/.flmnt/volumes).\n\n" +
		"With no baseline cached, it is fetched from the flmnt release this CLI build names (compose.yaml and the\n" +
		"evidence bundle, with their signatures) and cached only once both verify; `flmnt local update` moves to a\n" +
		"newer release. A cached baseline (~/.flmnt/harness/compose.yaml) and the evidence bundle beside it are\n" +
		"checked against flmnt's release key every time, before anything runs; a file the key did not sign is\n" +
		"refused. The merged stack is rendered with docker compose config and refused, with every reason, when\n" +
		"flmnt's harness.schema.json refuses it or it changes what the baseline holds (FLMNT-ADR-013 N5).\n\n" +
		"The node's secrets (each store's password, core's and engine's own passwords at the event store and the\n" +
		"cache, the harness CA, each store's TLS key, and the workflow\n" +
		"engine's: its database's password, the database's and the engine's TLS keys and the key of core's client\n" +
		"certificate) are minted once into the OS keychain. Every local command hands them, with the node's local\n" +
		"identity and the host credential's hash, to the docker compose process alone, as FLMNT_SECRET_ variables;\n" +
		"none is written to a file. Only the public certificates are written, under certs/ in the volumes path,\n" +
		"and the data directories are made there before compose runs, so a Linux daemon never makes them as root: the\n" +
		"workflow database's (workflow-db/data, 0700) and the stores' (eventstore/data, eventstore/logs, neo4j/data,\n" +
		"neo4j/logs and redis, 0777, since each store runs as its own non-root user).\n\n" +
		"The baseline needs Docker Engine 28 or later, since the workflow engine's health check mounts an image;\n" +
		"an older daemon, or one that does not answer, is refused before anything runs. It also needs this machine's\n" +
		"local identity and host credential, which `flmnt login --local` makes: without them it is refused before\n" +
		"anything runs, naming that step.\n\n" +
		"It returns once every service is healthy (one with no health check: running; a one-shot job: finished),\n" +
		"through docker compose up --wait, bounded at 200 seconds as flmnt's own integration tier bounds the same stack;\n" +
		"a service that turns unhealthy or exits fails it, and one not healthy when the bound passes is named.",
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runCompose(cmd, []string{"up", "-d", "--wait", "--wait-timeout", strconv.Itoa(upWaitSeconds)})
	},
}

var localDownCmd = &cobra.Command{
	Use:   "down",
	Short: "Stop the local flmnt node",
	Long:  "Stops the local node. Every store's data stays under the node's volumes path; deleting it is\nthe person's act, outside flmnt.",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runCompose(cmd, []string{"down", "--remove-orphans"})
	},
}

var localStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "List the local node's services",
	Long: "Lists the local node's running services with docker compose ps, each with the state of its own health\n" +
		"check (healthy, starting, unhealthy), the workflow engine's included, then the exports folder the running core\n" +
		"binds, and the folder this checkout declares when it differs (it takes effect at the next `flmnt local up`).",
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		if err := runCompose(cmd, []string{"ps"}); err != nil {
			return err
		}
		return printExportsFolder(cmd.OutOrStdout())
	},
}

var localComposeCmd = &cobra.Command{
	Use:                "compose [args...]",
	Short:              "Run any docker compose call on the local node's stack",
	Long:               "Runs `docker compose <args>` on the same stack `flmnt local up` starts, with the same volumes path:\nfor a seed job, a restart, a log tail.",
	DisableFlagParsing: true,
	RunE:               func(cmd *cobra.Command, args []string) error { return runCompose(cmd, args) },
}

func init() {
	localCmd.AddCommand(localUpCmd, localDownCmd, localStatusCmd, localComposeCmd)
}

// judgeStack renders the stack `local up` is about to run, as Compose merges it, and refuses it before anything runs
// when harness.schema.json refuses the rendering (FLMNT-ADR-013 N5). A checkout with no baseline cached runs its own
// files, which N5 does not govern.
func judgeStack(dir string, pc *setup.ProjectConfig, volumes, exports string, env []string) error {
	baseline, err := harness.Baseline()
	if err != nil {
		return err
	}
	if _, err := os.Stat(baseline); err != nil {
		return nil
	}
	stacked, err := renderStack(dir, pc, env)
	if err != nil {
		return err
	}
	reasons, err := harness.SchemaRefusals(stacked)
	if err != nil {
		return err
	}
	rendered, err := renderCompose(dir, env, "compose", "-f", baseline, "config", "--format", "json")
	if err != nil {
		return err
	}
	held, err := harness.BaselineRefusals(rendered, stacked, volumes, exports, dir)
	if err != nil {
		return err
	}
	reasons = append(reasons, held...)
	if len(reasons) > 0 {
		return fmt.Errorf("local up refuses the stack and runs nothing (FLMNT-ADR-013 N5):\n  %s", strings.Join(reasons, "\n  "))
	}
	return nil
}

// renderStack is `docker compose config --format json` over the files `local up` would run.
func renderStack(dir string, pc *setup.ProjectConfig, env []string) ([]byte, error) {
	argv, err := harness.ComposeArgs(dir, pc, []string{"config", "--format", "json"})
	if err != nil {
		return nil, err
	}
	return renderCompose(dir, env, argv...)
}

// renderCompose runs one rendering docker compose call and returns what it printed.
func renderCompose(dir string, env []string, argv ...string) ([]byte, error) {
	c := exec.Command("docker", argv...)
	c.Dir, c.Env = dir, env
	var stderr strings.Builder
	c.Stderr = &stderr
	out, err := c.Output()
	if err != nil {
		return nil, fmt.Errorf("docker compose could not render the stack: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// fetchPinnedBaseline fetches the baseline from the release this build names when none is cached (ADR-013 SL-2).
func fetchPinnedBaseline() error {
	baseline, err := harness.Baseline()
	if err != nil {
		return err
	}
	if _, err := os.Stat(baseline); err == nil || harness.PinnedRelease == "" {
		return nil
	}
	return harness.FetchBaseline(harness.PinnedRelease)
}

// preflightDocker refuses, before anything runs, a daemon too old for the baseline or one that does not answer. A
// checkout with no baseline cached runs its own files, which ask for nothing of the kind.
func preflightDocker() error {
	baseline, err := harness.Baseline()
	if err != nil {
		return err
	}
	if _, err := os.Stat(baseline); err != nil {
		return nil
	}
	c := exec.Command("docker", "version", "--format", "{{.Server.Version}}")
	var stderr strings.Builder
	c.Stderr = &stderr
	out, err := c.Output()
	if err != nil {
		return fmt.Errorf("local up could not ask Docker for its version: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return harness.RequireDockerEngine(string(out))
}

// requireLocalLogin refuses `local up` of the baseline before anything runs when this machine holds no local identity
// or no host credential: the baseline hands core both (CP-7, MR-12), `flmnt login --local` makes them, and compose
// would otherwise stop on an unset FLMNT_SECRET_LOCAL_IDENTITY (D5, the v2.4.0 release candidate). A project running
// only its own compose files needs neither.
func requireLocalLogin() error {
	baseline, err := harness.Baseline()
	if err != nil {
		return err
	}
	if _, err := os.Stat(baseline); err != nil {
		return nil
	}
	_, idErr := identity.Load()
	_, credErr := identity.HostCredential()
	if idErr == nil && credErr == nil {
		return nil
	}
	return errors.New("local up needs this machine's local identity and host credential, which `flmnt login --local` makes: run `flmnt login --local` first, then `flmnt local up`")
}

// upWaitSeconds bounds `local up`'s wait for every service's health: the bound flmnt's integration tier gives the same
// stack (`up -d --wait --wait-timeout 200`, xtask/src/integration.rs), so a stalled pull or a dependency that never
// starts cannot hang it (D4, the v2.4.0 release candidate).
const upWaitSeconds = 200

// composeService is one row of `docker compose ps --all --format json`.
type composeService struct {
	Service  string `json:"Service"`
	State    string `json:"State"`
	Health   string `json:"Health"`
	ExitCode int    `json:"ExitCode"`
}

// notHealthy is `local up`'s refusal when compose's wait fails: each service compose reports as not healthy, with its
// state. A healthy service, a running one with no health check and a one-shot job that finished are not named. With
// nothing to report, compose's own error stands.
func notHealthy(dir string, pc *setup.ProjectConfig, env []string, upErr error) error {
	argv, err := harness.ComposeArgs(dir, pc, []string{"ps", "--all", "--format", "json"})
	if err != nil {
		return upErr
	}
	out, err := renderCompose(dir, env, argv...)
	if err != nil {
		return upErr
	}
	var named []string
	for _, s := range parseComposePS(out) {
		switch {
		case s.Health != "" && s.Health != "healthy":
			named = append(named, s.Service+" ("+s.Health+")")
		case s.Health == "" && s.State == "exited" && s.ExitCode != 0:
			named = append(named, fmt.Sprintf("%s (exited %d)", s.Service, s.ExitCode))
		case s.Health == "" && s.State != "running" && s.State != "exited":
			named = append(named, s.Service+" ("+s.State+")")
		}
	}
	if len(named) == 0 {
		return upErr
	}
	return fmt.Errorf("local up: the wait for every service's health (bounded at %d seconds) ended with these not healthy: %s; `flmnt local status` shows them, and `flmnt local compose logs <service>` says why", upWaitSeconds, strings.Join(named, ", "))
}

// parseComposePS reads `docker compose ps --format json`: one object per line (compose 2.21 and later) or one array.
func parseComposePS(out []byte) []composeService {
	var all []composeService
	if err := json.Unmarshal(out, &all); err == nil {
		return all
	}
	for _, line := range strings.Split(string(out), "\n") {
		var s composeService
		if json.Unmarshal([]byte(strings.TrimSpace(line)), &s) == nil && s.Service != "" {
			all = append(all, s)
		}
	}
	return all
}
