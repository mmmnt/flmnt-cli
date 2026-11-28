package cmd

import (
	"fmt"
	"io"
	"os"

	"github.com/mmmnt/flmnt-cli/v2/internal/env"
	"github.com/mmmnt/flmnt-cli/v2/internal/health"
	"github.com/mmmnt/flmnt-cli/v2/internal/httpx"
	"github.com/spf13/cobra"
)

var healthCmd = &cobra.Command{
	Use:   "health",
	Short: "Check the health of the flmnt server this session talks to",
	Long: "Probes /health on the configured server — the local harness when the server URL is loopback,\n" +
		"the hosted MCP otherwise — and says which environment that is. CORE_URL, ENGINE_URL and\n" +
		"FLMNT_PROXY_PORT add probes for the older host-port local stack only when they are set. On a\n" +
		"local server the local identity is reported too: its sub, or that there is none.",
	Run: func(cmd *cobra.Command, args []string) {
		serverURL := resolveAuthServerURL(cmd)
		cfg := health.Config{
			ServerURL: serverURL,
			CoreURL:   os.Getenv("CORE_URL"),
			EngineURL: os.Getenv("ENGINE_URL"),
		}
		if port := env.Get("PROXY_PORT"); port != "" {
			cfg.ProxyURL = "http://localhost:" + port
		}
		results := health.Check(cfg)
		if httpx.IsLoopback(serverURL) {
			results = append(results, localIdentityResult())
		}
		out := cmd.OutOrStdout()
		fmt.Fprintln(out, HealthEnvironmentLine(serverURL))
		if !RenderHealth(out, results) {
			os.Exit(1)
		}
	},
}

// HealthEnvironmentLine says which server the probe is about, in the words scripts/env.sh uses.
func HealthEnvironmentLine(serverURL string) string {
	switch {
	case serverURL == "":
		return "environment  unresolved — no server URL (flmnt login, FLMNT_SERVER_URL, --server-url or flmnt setup)"
	case httpx.IsLoopback(serverURL):
		return fmt.Sprintf("environment  local (%s)", serverURL)
	default:
		return fmt.Sprintf("environment  hosted (%s)", serverURL)
	}
}

// localIdentityResult reports the local identity on a local server: this machine's flmnt acts as it,
// and the CLI sends no token (CD-10), so the identity `flmnt login --local` records is what a local
// session stands on. The hooks stay quiet by contract, so its absence would otherwise surface nowhere.
func localIdentityResult() health.Result {
	id, err := identityLoad()
	if err != nil || id.Sub == "" {
		return health.Result{Service: "identity", OK: false, Message: "no local identity: run `flmnt login --local`"}
	}
	return health.Result{Service: "identity", OK: true, Message: id.Sub}
}

func RenderHealth(w io.Writer, results []health.Result) bool {
	allOK, localDown := true, false
	for _, r := range results {
		if !r.OK {
			allOK = false
			localDown = localDown || (r.Service != "mcp" && r.Service != "identity")
		}
	}
	if localDown {
		fmt.Fprintln(w, "local stack — hosted flmnt and its MCP tools do not depend on these:")
	}
	for _, r := range results {
		status := "ok"
		if r.Service == "identity" && r.OK {
			status = "ok — " + r.Message
		}
		if !r.OK {
			status = "down — " + r.Message
		}
		fmt.Fprintf(w, "%-10s %s\n", r.Service, status)
	}
	return allOK
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func init() {
	healthCmd.Flags().String("server-url", "", "flmnt server URL (default: FLMNT_SERVER_URL / this repo's config / login config)")
	rootCmd.AddCommand(healthCmd)
}
