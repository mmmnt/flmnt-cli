package setup

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func readSettings(t *testing.T, dir string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, ".claude", "settings.local.json"))
	if err != nil {
		t.Fatalf("read settings: %v", err)
	}
	var s map[string]any
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatalf("unmarshal settings: %v", err)
	}
	return s
}

func TestRunInstallsCommandsHooksAndFullMap(t *testing.T) {
	dir := t.TempDir()
	if err := Run(Config{ServerURL: "https://x/mcp", ProjectID: "p", ProxyPort: 9876, Dir: dir}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	// Every command in the catalog is written — counted FROM the catalog, not from a literal that
	// goes stale the moment one is added or (as with flmnt-hydrate) removed.
	catalog, err := assets.ReadDir("assets/commands")
	if err != nil {
		t.Fatalf("read catalog: %v", err)
	}
	cmds, err := os.ReadDir(filepath.Join(dir, ".claude", "commands"))
	if err != nil {
		t.Fatalf("read commands: %v", err)
	}
	if len(cmds) != len(catalog) {
		t.Fatalf("commands = %d, want %d (the catalog's size)", len(cmds), len(catalog))
	}
	if _, err := os.Stat(filepath.Join(dir, ".claude", "commands", "flmnt-recall.md")); err != nil {
		t.Fatalf("flmnt-recall.md missing: %v", err)
	}

	// Hook scripts written + executable.
	scripts, _ := HookScriptsDir()
	gate := filepath.Join(scripts, "causal-ref-gate.sh")
	fi, err := os.Stat(gate)
	if err != nil {
		t.Fatalf("causal-ref-gate.sh missing: %v", err)
	}
	if fi.Mode()&0o111 == 0 {
		t.Fatalf("hook script not executable: %v", fi.Mode())
	}

	// Full lifecycle hook map.
	s := readSettings(t, dir)
	hooks, ok := s["hooks"].(map[string]any)
	if !ok {
		t.Fatal("no hooks map")
	}
	for _, ev := range []string{"SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse", "PreCompact", "SubagentStop", "Stop", "SessionEnd"} {
		if _, ok := hooks[ev]; !ok {
			t.Fatalf("missing hook event %s", ev)
		}
	}

	// Permissions grant the kit tools.
	perms := s["permissions"].(map[string]any)
	allow := perms["allow"].([]any)
	if len(allow) < len(kitTools) {
		t.Fatalf("allow = %d, want >= %d", len(allow), len(kitTools))
	}
}

func readMCPServers(t *testing.T, dir string) map[string]map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, ".mcp.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		McpServers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return f.McpServers
}

const richMCPSeed = `{
  "mcpServers": {
    "atlassian": { "type": "stdio", "command": "uvx", "args": ["mcp-atlassian"], "env": { "JIRA_URL": "https://x/" } },
    "quorum": { "type": "http", "url": "http://localhost:8000/mcp", "headersHelper": "bash scripts/h.sh", "headers": { "X-Workspace-Id": "quorum" } }
  }
}`

// Default (direct) mode: write a direct `flmnt` entry to ServerURL, no proxy, preserve others.
func TestRunDirectModePreservesServersAndWritesDirectEntry(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".mcp.json"), []byte(richMCPSeed), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Run(Config{ServerURL: "https://mcp.staging.flmnt.dev/mcp?workspace=w", ProjectID: "p", ProxyPort: 9876, Dir: dir}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	s := readMCPServers(t, dir)

	// stdio command/args/env preserved verbatim — the old {type,url} round-trip dropped these.
	if at := s["atlassian"]; at["command"] != "uvx" || at["args"] == nil || at["env"] == nil {
		t.Fatalf("atlassian not preserved: %v", at)
	}
	// existing `quorum` entry untouched (url + headersHelper intact).
	if q := s["quorum"]; q["url"] != "http://localhost:8000/mcp" || q["headersHelper"] == nil {
		t.Fatalf("quorum clobbered: %v", q)
	}
	// managed direct entry written to ServerURL.
	if f := s["flmnt"]; f == nil || f["url"] != "https://mcp.staging.flmnt.dev/mcp?workspace=w" {
		t.Fatalf("direct flmnt entry wrong: %v", f)
	}
	// no proxy entry in default mode.
	if _, ok := s["flmnt-proxy"]; ok {
		t.Fatalf("flmnt-proxy should not be written in direct mode: %v", s["flmnt-proxy"])
	}
}

// --proxy mode: write the `flmnt-proxy` localhost entry, preserve others.
func TestRunProxyModeWritesProxyEntry(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".mcp.json"), []byte(richMCPSeed), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Run(Config{ServerURL: "u", ProjectID: "p", ProxyPort: 9876, Proxy: true, Dir: dir}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	s := readMCPServers(t, dir)

	if at := s["atlassian"]; at["command"] != "uvx" {
		t.Fatalf("atlassian not preserved: %v", at)
	}
	if p := s["flmnt-proxy"]; p == nil || p["url"] != "http://localhost:9876/mcp" {
		t.Fatalf("flmnt-proxy entry wrong: %v", p)
	}
}

// Switching from --proxy back to direct removes the stale setup-managed flmnt-proxy entry.
func TestRunDirectModeDropsStaleProxyEntry(t *testing.T) {
	dir := t.TempDir()
	if err := Run(Config{ServerURL: "https://r/mcp", ProxyPort: 9876, Proxy: true, Dir: dir}); err != nil {
		t.Fatalf("Run proxy: %v", err)
	}
	if err := Run(Config{ServerURL: "https://r/mcp", ProxyPort: 9876, Dir: dir}); err != nil {
		t.Fatalf("Run direct: %v", err)
	}
	s := readMCPServers(t, dir)
	if _, ok := s["flmnt-proxy"]; ok {
		t.Fatalf("stale flmnt-proxy not removed when switching to direct: %v", s)
	}
	if f := s["flmnt"]; f == nil || f["url"] != "https://r/mcp" {
		t.Fatalf("direct flmnt entry wrong: %v", f)
	}
}

func TestRunPreservesExistingSettingsAndMergesPermissions(t *testing.T) {
	dir := t.TempDir()
	claude := filepath.Join(dir, ".claude")
	if err := os.MkdirAll(claude, 0o755); err != nil {
		t.Fatal(err)
	}
	seed := `{"enabledMcpjsonServers":["atlassian"],"permissions":{"allow":["custom__tool"],"deny":["bad__tool"]}}`
	if err := os.WriteFile(filepath.Join(claude, "settings.local.json"), []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := Run(Config{ServerURL: "u", ProjectID: "p", ProxyPort: 9876, Dir: dir}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	s := readSettings(t, dir)
	if _, ok := s["enabledMcpjsonServers"]; !ok {
		t.Fatal("dropped unmanaged key enabledMcpjsonServers")
	}
	perms := s["permissions"].(map[string]any)
	if perms["deny"] == nil {
		t.Fatal("dropped existing permissions.deny")
	}
	allow := perms["allow"].([]any)
	has := func(x string) bool {
		for _, a := range allow {
			if a == x {
				return true
			}
		}
		return false
	}
	if !has("custom__tool") {
		t.Fatal("dropped existing allow entry")
	}
	if !has("mcp__flmnt__record_metric") {
		t.Fatal("did not merge kit tool into allow")
	}
}

func TestPrecompactHookNeverFabricatesStreamIDs(t *testing.T) {
	b, err := assets.ReadFile("assets/hooks/precompact-checkpoint.sh")
	if err != nil {
		t.Fatalf("read embedded hook: %v", err)
	}
	script := string(b)
	if strings.Contains(script, `${_root//\//-}`) {
		t.Fatal("precompact hook derives a stream id from the filesystem path; stream ids are strict and must be resolved via list_streams")
	}
	if !strings.Contains(script, "list_streams") {
		t.Fatal("precompact hook must direct the model to resolve stream ids via list_streams")
	}
}

// The kit granted `mcp__flmnt__hydrate_artifact` and installed a /flmnt-hydrate command that calls
// it. That tool was deleted from the MCP surface on 2026-07-14 (cdc6883c, "drop hydrate_artifact per
// the graph-first ingestion decision") along with this very command file — and `flmnt setup` put it
// back in every repo it touched, because the asset survived here. A catalog entry for a tool the
// server does not register is a command that can only ever fail.
func TestTheKitGrantsNoToolTheServerDoesNotHave(t *testing.T) {
	for _, tool := range kitTools {
		if strings.Contains(tool, "hydrate_artifact") {
			t.Errorf("kitTools grants %q, which the MCP server has not registered since 2026-07-14", tool)
		}
	}
}

func TestTheCommandCatalogShipsNoDeadCommand(t *testing.T) {
	entries, err := assets.ReadDir("assets/commands")
	if err != nil {
		t.Fatalf("reading the command catalog: %v", err)
	}
	for _, e := range entries {
		if e.Name() == "flmnt-hydrate.md" {
			t.Error("the catalog still ships flmnt-hydrate.md, whose only tool call does not exist")
		}
	}
}

/*
setup resolved the workspace NAME the founder typed and then threw it away, writing only the id. So

	`whoami` inside a configured repo answered with a UUID while the same command outside one answered
	with a name — one command, two vocabularies, for want of a field setup already held.
*/
func TestSetupWritesTheWorkspaceNameBesideItsID(t *testing.T) {
	dir := t.TempDir()

	if err := Run(Config{ServerURL: "https://x/mcp", ProjectID: "p", ProjectName: "quorum", ProxyPort: 9876, Dir: dir}); err != nil {
		t.Fatal(err)
	}

	pc, err := LoadProjectConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if pc.ProjectName != "quorum" {
		t.Errorf("want the name persisted so whoami can say it; got %q", pc.ProjectName)
	}
}

/*
The doctrine corpus lives in a DIFFERENT workspace from the one the repo records into — quorum

	records into bc674142 while the methodology is in d6dd5b65 — so the SessionStart refresh cannot
	reuse ProjectID. Setup has to be told, and records it so the hook can name it.
*/
func TestSetupRecordsWhichWorkspaceHoldsTheCorpus(t *testing.T) {
	dir := t.TempDir()

	if err := Run(Config{ServerURL: "https://x/mcp", ProjectID: "p", CorpusProject: "d6dd5b65", ProxyPort: 9876, Dir: dir}); err != nil {
		t.Fatal(err)
	}

	pc, err := LoadProjectConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if pc.CorpusProject != "d6dd5b65" {
		t.Errorf("want the corpus workspace recorded; got %q", pc.CorpusProject)
	}
}

/*
The refresh is wired ONLY when this repo has a corpus. A repo without one must not gain a

	SessionStart command that renders nothing — an always-failing hook, even a quiet one, is a
	round-trip on every session start for no result.
*/
func TestSetupWiresTheCorpusRefreshOnlyWhenThereIsACorpus(t *testing.T) {
	sessionStart := func(cfg Config) string {
		hooks := buildHooks(cfg)
		var all string
		for _, m := range hooks["SessionStart"] {
			for _, h := range m.Hooks {
				all += h.Command + "\n"
			}
		}
		return all
	}

	withCorpus := sessionStart(Config{CorpusProject: "d6dd5b65"})
	if !strings.Contains(withCorpus, "flmnt corpus --hook --project d6dd5b65") {
		t.Errorf("a repo with a corpus must refresh it on SessionStart; got\n%s", withCorpus)
	}

	without := sessionStart(Config{})
	if strings.Contains(without, "corpus") {
		t.Errorf("a repo with no corpus must not gain a refresh that can only render nothing; got\n%s", without)
	}
}

/*
Founder ruling: "setup should override the flmnt key no matter what". A loopback `flmnt` entry that

	carried a headersHelper (the retired quorum helper) is rewritten to what setup was asked for like
	any other; the other servers stay verbatim.
*/
func TestRunRewritesALoopbackFlmntEntryThatCarriesAHeadersHelper(t *testing.T) {
	dir := t.TempDir()
	seed := `{"mcpServers":{"atlassian":{"type":"stdio","command":"uvx"},"flmnt":{"type":"http","url":"http://localhost:8000/mcp","headersHelper":"bash scripts/mcp-auth-header.sh"}}}`
	if err := os.WriteFile(filepath.Join(dir, ".mcp.json"), []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := Run(Config{ServerURL: "https://mcp.production.flmnt.ai", ProjectID: "p", ProxyPort: 9876, Dir: dir}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	s := readMCPServers(t, dir)
	if f := s["flmnt"]; f["url"] != "https://mcp.production.flmnt.ai" || f["headersHelper"] != nil {
		t.Errorf("the flmnt entry must follow --server-url no matter what: %v", f)
	}
	if _, ok := s["atlassian"]; !ok {
		t.Error("the other server must survive verbatim")
	}
}

/*
The harness publishes its router on the host and the checkout DECLARES where, in .flmnt.json. setup

	rewrites that file on every run, so a declaration it does not know would be dropped the next time
	anyone re-ran setup; the field is read back and written out.
*/
func TestRunPreservesTheLocalGraphQLEndpointDeclaration(t *testing.T) {
	dir := t.TempDir()
	seed := `{"server_url":"https://mcp.production.flmnt.ai","project_id":"bc674142","local_graphql_endpoint":"http://localhost:4000/graphql"}`
	if err := os.WriteFile(filepath.Join(dir, ".quorum.json"), []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := Run(Config{ServerURL: "https://mcp.production.flmnt.ai", ProjectID: "bc674142", ProxyPort: 9876, Dir: dir}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	pc, err := LoadProjectConfig(dir)
	if err != nil || pc.LocalGraphQLEndpoint != "http://localhost:4000/graphql" {
		t.Fatalf("got %+v err %v", pc, err)
	}
}

/*
The `flmnt` entry setup writes is URL-ONLY in both environments — `{"type":"http","url":<server>}` —

	no headersHelper and no headers (QRM-ADR-015 §1). A local server authorizes the way a hosted one
	does: the client runs the OAuth flow the MCP advertises, and a loopback `flmnt local approve`
	stands in for the browser.
*/
func TestRunWritesAURLOnlyFlmntEntryForLocalAndHostedServers(t *testing.T) {
	for _, server := range []string{"http://localhost:8000/mcp", "https://mcp.production.flmnt.ai/mcp"} {
		dir := t.TempDir()
		if err := Run(Config{ServerURL: server, ProjectID: "p", ProxyPort: 9876, Dir: dir}); err != nil {
			t.Fatalf("Run(%s): %v", server, err)
		}
		f := readMCPServers(t, dir)["flmnt"]
		if len(f) != 2 || f["type"] != "http" || f["url"] != server {
			t.Errorf("%s: want exactly {type:http,url:%s}, got %v", server, server, f)
		}
	}
}

func TestLoadProjectConfigReadsFlmntJSON(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".flmnt.json"), []byte(`{"server_url":"http://localhost:8000/mcp","project_id":"p-flmnt"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	pc, err := LoadProjectConfig(dir)
	if err != nil {
		t.Fatalf("LoadProjectConfig: %v", err)
	}
	if pc.ProjectID != "p-flmnt" {
		t.Fatalf("project_id = %q, want p-flmnt", pc.ProjectID)
	}
}

func TestRunWritesFlmntJSON(t *testing.T) {
	dir := t.TempDir()
	if err := Run(Config{ServerURL: "http://localhost:8000/mcp", ProjectID: "p-written", Dir: dir}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	var pc ProjectConfig
	b, err := os.ReadFile(filepath.Join(dir, ".flmnt.json"))
	if err != nil {
		t.Fatalf("read .flmnt.json: %v", err)
	}
	if err := json.Unmarshal(b, &pc); err != nil || pc.ProjectID != "p-written" {
		t.Fatalf(".flmnt.json = %s (%v), want project_id p-written", b, err)
	}
}

func TestRunPreservesTheVolumesPathDeclaration(t *testing.T) {
	dir := t.TempDir()
	seed := `{"server_url":"http://localhost:8000/mcp","project_id":"p","volumes_path":"~/.flmnt/volumes"}`
	if err := os.WriteFile(filepath.Join(dir, ".flmnt.json"), []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := Run(Config{ServerURL: "http://localhost:8000/mcp", ProjectID: "p", Dir: dir}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	pc, err := LoadProjectConfig(dir)
	if err != nil || pc.VolumesPath != "~/.flmnt/volumes" {
		t.Fatalf("got %+v err %v", pc, err)
	}
}

// exports_path is a declared key (FLMNT-ADR-007 §2 as amended 2026-12-17): setup reads it and never drops it.
func TestRunPreservesTheExportsPathDeclaration(t *testing.T) {
	dir := t.TempDir()
	seed := `{"server_url":"http://localhost:8000/mcp","project_id":"p","exports_path":"~/archives"}`
	if err := os.WriteFile(filepath.Join(dir, ".flmnt.json"), []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := Run(Config{ServerURL: "http://localhost:8000/mcp", ProjectID: "p", Dir: dir}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	pc, err := LoadProjectConfig(dir)
	if err != nil || pc.ExportsPath != "~/archives" {
		t.Fatalf("got %+v err %v", pc, err)
	}
}

func TestLegacyProjectConfigIsReportedOnlyWhenTheCheckoutHoldsTheFormerNameAlone(t *testing.T) {
	legacy, both := t.TempDir(), t.TempDir()
	for _, d := range []string{legacy, both} {
		if err := os.WriteFile(filepath.Join(d, ".quorum.json"), []byte(`{"server_url":"x"}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(both, ".flmnt.json"), []byte(`{"server_url":"x"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	if !UsesLegacyProjectConfig(legacy) || UsesLegacyProjectConfig(both) || UsesLegacyProjectConfig(t.TempDir()) {
		t.Fatal("want true only for a checkout holding .quorum.json alone")
	}
}

func TestRunPreservesTheHarnessDeclarations(t *testing.T) {
	dir := t.TempDir()
	seed := `{"server_url":"http://localhost:8000/mcp","project_id":"p","compose_files":["docker/a.yml","docker/b.yml"],"env_file":".env.local"}`
	if err := os.WriteFile(filepath.Join(dir, ".flmnt.json"), []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := Run(Config{ServerURL: "http://localhost:8000/mcp", ProjectID: "p", Dir: dir}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	pc, err := LoadProjectConfig(dir)
	if err != nil || strings.Join(pc.ComposeFiles, ",") != "docker/a.yml,docker/b.yml" || pc.EnvFile != ".env.local" {
		t.Fatalf("got %+v err %v", pc, err)
	}
}

func TestRunKeepsKeysItDoesNotOwn(t *testing.T) {
	dir := t.TempDir()
	seed := `{"server_url":"http://localhost:8000/mcp","project_id":"p","tool":{"store":".tool","port":1}}`
	if err := os.WriteFile(filepath.Join(dir, ".flmnt.json"), []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := Run(Config{ServerURL: "http://localhost:8000/mcp", ProjectID: "p2", Dir: dir}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	var got struct {
		ProjectID string         `json:"project_id"`
		Tool      map[string]any `json:"tool"`
	}
	b, _ := os.ReadFile(filepath.Join(dir, ".flmnt.json"))
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got.ProjectID != "p2" || got.Tool["store"] != ".tool" || got.Tool["port"] != float64(1) {
		t.Fatalf(".flmnt.json = %s", b)
	}
}

func TestRunRefusesAMalformedFlmntJSONAndWritesNothing(t *testing.T) {
	dir := t.TempDir()
	seed := "{\n  \"server_url\": \"http://localhost:8000/mcp\",\n  \"tool\": {\"store\": \".tool\",}\n}"
	if err := os.WriteFile(filepath.Join(dir, ".flmnt.json"), []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}

	err := Run(Config{ServerURL: "http://localhost:8000/mcp", ProjectID: "p", Dir: dir})

	if err == nil || !strings.Contains(err.Error(), ".flmnt.json") || !strings.Contains(err.Error(), "line 3") {
		t.Fatalf("Run error = %v, want one naming .flmnt.json and line 3", err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, ".flmnt.json")); string(b) != seed {
		t.Fatalf(".flmnt.json rewritten: %s", b)
	}
	if _, statErr := os.Stat(filepath.Join(dir, ".mcp.json")); statErr == nil {
		t.Fatal(".mcp.json written after a refused .flmnt.json")
	}
}

func TestRunRefusesAMalformedLegacyQuorumJSONAndWritesNothing(t *testing.T) {
	dir := t.TempDir()
	seed := `{"server_url": "http://localhost:8000/mcp" "project_id": "p"}`
	if err := os.WriteFile(filepath.Join(dir, ".quorum.json"), []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}

	err := Run(Config{ServerURL: "http://localhost:8000/mcp", ProjectID: "p", Dir: dir})

	if err == nil || !strings.Contains(err.Error(), ".quorum.json") || !strings.Contains(err.Error(), "line 1") {
		t.Fatalf("Run error = %v, want one naming .quorum.json and line 1", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, ".flmnt.json")); statErr == nil {
		t.Fatal(".flmnt.json written after a refused .quorum.json")
	}
}

func TestRunRefusesAMalformedMCPJSONAndWritesNothing(t *testing.T) {
	dir := t.TempDir()
	seed := `{"mcpServers": {"mine": {"type": "stdio", "command": "x"}}`
	if err := os.WriteFile(filepath.Join(dir, ".mcp.json"), []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}

	err := Run(Config{ServerURL: "http://localhost:8000/mcp", ProjectID: "p", Dir: dir})

	if err == nil || !strings.Contains(err.Error(), ".mcp.json") || !strings.Contains(err.Error(), "line 1") {
		t.Fatalf("Run error = %v, want one naming .mcp.json and line 1", err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, ".mcp.json")); string(b) != seed {
		t.Fatalf(".mcp.json rewritten: %s", b)
	}
	if _, statErr := os.Stat(filepath.Join(dir, ".flmnt.json")); statErr == nil {
		t.Fatal(".flmnt.json written after a refused .mcp.json")
	}
}

func TestRunRefusesAMalformedSettingsLocalJSONAndWritesNothing(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	seed := "{\n  \"enabledMcpjsonServers\": [\"mine\"]\n  \"env\": {}\n}"
	if err := os.WriteFile(filepath.Join(dir, ".claude", "settings.local.json"), []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}

	err := Run(Config{ServerURL: "http://localhost:8000/mcp", ProjectID: "p", Dir: dir})

	if err == nil || !strings.Contains(err.Error(), "settings.local.json") || !strings.Contains(err.Error(), "line 3") {
		t.Fatalf("Run error = %v, want one naming settings.local.json and line 3", err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, ".claude", "settings.local.json")); string(b) != seed {
		t.Fatalf("settings.local.json rewritten: %s", b)
	}
	if _, statErr := os.Stat(filepath.Join(dir, ".flmnt.json")); statErr == nil {
		t.Fatal(".flmnt.json written after a refused settings.local.json")
	}
}

func TestRunKeepsTopLevelMCPJSONKeysItDoesNotOwn(t *testing.T) {
	dir := t.TempDir()
	seed := `{"mcpServers": {"mine": {"type": "stdio", "command": "x"}}, "x-team": {"owner": "ops"}}`
	if err := os.WriteFile(filepath.Join(dir, ".mcp.json"), []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := Run(Config{ServerURL: "http://localhost:8000/mcp", ProjectID: "p", Dir: dir}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	var got struct {
		McpServers map[string]any `json:"mcpServers"`
		Team       map[string]any `json:"x-team"`
	}
	b, _ := os.ReadFile(filepath.Join(dir, ".mcp.json"))
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got.Team["owner"] != "ops" || got.McpServers["mine"] == nil || got.McpServers["flmnt"] == nil {
		t.Fatalf(".mcp.json = %s", b)
	}
}

func TestRunWritesSettingsOverASettingsLocalJSONHoldingNull(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".claude", "settings.local.json"), []byte("null"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := Run(Config{ServerURL: "http://localhost:8000/mcp", ProjectID: "p", Dir: dir}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if readSettings(t, dir)["hooks"] == nil {
		t.Fatal("hooks missing")
	}
}

func runPrecompact(t *testing.T, env ...string) string {
	t.Helper()
	return runPrecompactWithInput(t, "", env...)
}

func runPrecompactWithInput(t *testing.T, stdin string, env ...string) string {
	t.Helper()
	b, err := assets.ReadFile("assets/hooks/precompact-checkpoint.sh")
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "precompact-checkpoint.sh")
	if err := os.WriteFile(script, b, 0o755); err != nil {
		t.Fatal(err)
	}
	c := exec.Command("bash", script)
	c.Env = append([]string{"PATH=" + os.Getenv("PATH")}, env...)
	c.Stdin = strings.NewReader(stdin)
	out, err := c.Output()
	if err != nil {
		t.Fatalf("precompact hook: %v", err)
	}
	return string(out)
}

func TestPrecompactHookNamesTheProjectFromFlmntProjectIDOverQuorumProjectID(t *testing.T) {
	out := runPrecompact(t, "FLMNT_PROJECT_ID=ws-flmnt", "QUORUM_PROJECT_ID=ws-quorum")
	if !strings.Contains(out, "ws-flmnt::plan") || strings.Contains(out, "ws-quorum") {
		t.Fatalf("got %q", out)
	}
}

func TestPrecompactHookStillNamesTheProjectFromQuorumProjectIDAlone(t *testing.T) {
	out := runPrecompact(t, "QUORUM_PROJECT_ID=ws-quorum")
	if !strings.Contains(out, "ws-quorum::plan") {
		t.Fatalf("got %q", out)
	}
}

func TestPrecompactHookPointsWriteKeyframeAtTheSessionKeyframeStream(t *testing.T) {
	out := runPrecompactWithInput(t, `{"session_id":"sess-1","hook_event_name":"PreCompact"}`, "FLMNT_PROJECT_ID=ws-1")
	if !strings.Contains(out, "write_keyframe on 'ws-1::sess-1::keyframe'") || strings.Contains(out, "::domain") {
		t.Fatalf("got %q", out)
	}
}

func TestPrecompactHookWithoutAProjectPointsAtTheStreamTheSessionStartHookNamed(t *testing.T) {
	out := runPrecompactWithInput(t, `{"session_id":"sess-1"}`)
	if !strings.Contains(out, "write_keyframe on this session's keyframe stream") || strings.Contains(out, "domain stream") {
		t.Fatalf("got %q", out)
	}
}

func hookCommands(t *testing.T, dir, event string) []string {
	t.Helper()
	hooks, _ := readSettings(t, dir)["hooks"].(map[string]any)
	var out []string
	groups, _ := hooks[event].([]any)
	for _, g := range groups {
		entries, _ := g.(map[string]any)["hooks"].([]any)
		for _, e := range entries {
			out = append(out, e.(map[string]any)["command"].(string))
		}
	}
	return out
}

func count(list []string, want string) int {
	n := 0
	for _, s := range list {
		if s == want {
			n++
		}
	}
	return n
}

func seedSettings(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".claude", "settings.local.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRunInstallsSessionStartOnSessionStartAndGateOnUserPromptSubmit(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{ServerURL: "u", ProjectID: "p", Dir: dir, SessionStartCmd: "/bin/flmnt session-start", GateCmd: "/bin/flmnt gate"}
	if err := Run(cfg); err != nil {
		t.Fatal(err)
	}
	if got := hookCommands(t, dir, "SessionStart"); count(got, "/bin/flmnt session-start") != 1 {
		t.Fatalf("SessionStart = %v", got)
	}
	if got := hookCommands(t, dir, "UserPromptSubmit"); count(got, "/bin/flmnt gate") != 1 {
		t.Fatalf("UserPromptSubmit = %v", got)
	}
}

func TestTheSessionStartHookDefaultsToTheBareCommand(t *testing.T) {
	first := buildHooks(Config{})["SessionStart"][0].Hooks[0].Command
	if first != "flmnt session-start" {
		t.Fatalf("SessionStart opens with %q", first)
	}
}

func TestRunKeepsHooksItDoesNotOwn(t *testing.T) {
	dir := t.TempDir()
	seedSettings(t, dir, `{"hooks":{
		"UserPromptSubmit":[{"matcher":"","hooks":[{"type":"command","command":"\"$CLAUDE_PROJECT_DIR/scripts/mine.sh\"","timeout":5}]}],
		"Notification":[{"matcher":"","hooks":[{"type":"command","command":"say done"}]}]}}`)
	if err := Run(Config{ServerURL: "u", ProjectID: "p", Dir: dir}); err != nil {
		t.Fatal(err)
	}
	if got := hookCommands(t, dir, "UserPromptSubmit"); count(got, `"$CLAUDE_PROJECT_DIR/scripts/mine.sh"`) != 1 || count(got, "flmnt gate") != 1 {
		t.Fatalf("UserPromptSubmit = %v", got)
	}
	if got := hookCommands(t, dir, "Notification"); count(got, "say done") != 1 {
		t.Fatalf("Notification = %v", got)
	}
	b, _ := os.ReadFile(filepath.Join(dir, ".claude", "settings.local.json"))
	if !strings.Contains(string(b), `"timeout": 5`) {
		t.Fatalf("a kept hook loses its other fields: %s", b)
	}
}

func TestRunTwiceWritesTheSameSettings(t *testing.T) {
	dir := t.TempDir()
	seedSettings(t, dir, `{"hooks":{"UserPromptSubmit":[{"matcher":"","hooks":[{"type":"command","command":"mine.sh"}]}]}}`)
	cfg := Config{ServerURL: "u", ProjectID: "p", Dir: dir, SessionStartCmd: "/bin/flmnt session-start", GateCmd: "/bin/flmnt gate"}
	if err := Run(cfg); err != nil {
		t.Fatal(err)
	}
	first, _ := os.ReadFile(filepath.Join(dir, ".claude", "settings.local.json"))
	if err := Run(cfg); err != nil {
		t.Fatal(err)
	}
	second, _ := os.ReadFile(filepath.Join(dir, ".claude", "settings.local.json"))
	if string(first) != string(second) {
		t.Fatalf("second run changed settings:\n%s\n---\n%s", first, second)
	}
}

func TestRunReplacesTheKitHooksAnEarlierRunWroteFromAnotherBinaryPath(t *testing.T) {
	dir := t.TempDir()
	seedSettings(t, dir, `{"hooks":{
		"SessionStart":[{"matcher":"","hooks":[{"type":"command","command":"/old/bin/flmnt brief"},{"type":"command","command":"/old/bin/flmnt session-start"}]}],
		"UserPromptSubmit":[{"matcher":"","hooks":[{"type":"command","command":"/old/bin/flmnt gate"},{"type":"command","command":"\"$CLAUDE_PROJECT_DIR/.claude/flmnt-hooks/plan-detection.sh\""}]}]}}`)
	cfg := Config{ServerURL: "u", ProjectID: "p", Dir: dir, SessionStartCmd: "/new/bin/flmnt session-start", GateCmd: "/new/bin/flmnt gate", BriefCmd: "/new/bin/flmnt brief"}
	if err := Run(cfg); err != nil {
		t.Fatal(err)
	}
	ss := hookCommands(t, dir, "SessionStart")
	ups := hookCommands(t, dir, "UserPromptSubmit")
	if count(ss, "/old/bin/flmnt session-start") != 0 || count(ss, "/old/bin/flmnt brief") != 0 || count(ss, "/new/bin/flmnt session-start") != 1 {
		t.Fatalf("SessionStart = %v", ss)
	}
	if count(ups, "/old/bin/flmnt gate") != 0 || count(ups, `"$CLAUDE_PROJECT_DIR/.claude/flmnt-hooks/plan-detection.sh"`) != 0 || count(ups, `"`+filepath.Join(mustHookScriptsDir(t), "plan-detection.sh")+`"`) != 1 {
		t.Fatalf("UserPromptSubmit = %v", ups)
	}
}

func TestRunRefusesSettingsWhoseHooksAreNotAHookMapAndWritesNothing(t *testing.T) {
	dir := t.TempDir()
	seed := `{"hooks":{"UserPromptSubmit":"mine.sh"}}`
	seedSettings(t, dir, seed)
	err := Run(Config{ServerURL: "u", ProjectID: "p", Dir: dir})
	if err == nil || !strings.Contains(err.Error(), "settings.local.json") || !strings.Contains(err.Error(), "UserPromptSubmit") {
		t.Fatalf("Run error = %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, ".claude", "settings.local.json")); string(b) != seed {
		t.Fatalf("settings.local.json rewritten: %s", b)
	}
	if _, statErr := os.Stat(filepath.Join(dir, ".flmnt.json")); statErr == nil {
		t.Fatal(".flmnt.json written after refused settings")
	}
}

func TestCheckConfigsRefusesSettingsWhoseHooksAreNotAHookMap(t *testing.T) {
	dir := t.TempDir()
	seedSettings(t, dir, `{"hooks":{"SessionStart":[{"matcher":"","hooks":"flmnt brief"}]}}`)
	if err := CheckConfigs(dir); err == nil || !strings.Contains(err.Error(), "hooks.SessionStart") {
		t.Fatalf("CheckConfigs error = %v", err)
	}
}

func TestRunKeepsAUsersOwnFlmntHookWithOtherArguments(t *testing.T) {
	dir := t.TempDir()
	seedSettings(t, dir, `{"hooks":{
		"SessionStart":[{"matcher":"","hooks":[{"type":"command","command":"flmnt brief --foo"},{"type":"command","command":"/old/bin/flmnt brief"}]}],
		"Notification":[{"matcher":"","hooks":[{"type":"command","command":"/usr/local/bin/flmnt record --mine"}]}]}}`)
	cfg := Config{ServerURL: "u", ProjectID: "p", Dir: dir, SessionStartCmd: "/new/bin/flmnt session-start", BriefCmd: "/new/bin/flmnt brief"}
	if err := Run(cfg); err != nil {
		t.Fatal(err)
	}
	first, _ := os.ReadFile(filepath.Join(dir, ".claude", "settings.local.json"))
	ss := hookCommands(t, dir, "SessionStart")
	if count(ss, "flmnt brief --foo") != 1 || count(ss, "/old/bin/flmnt brief") != 0 || count(ss, "/new/bin/flmnt brief") != 1 {
		t.Fatalf("SessionStart = %v", ss)
	}
	if got := hookCommands(t, dir, "Notification"); count(got, "/usr/local/bin/flmnt record --mine") != 1 {
		t.Fatalf("Notification = %v", got)
	}
	if err := Run(cfg); err != nil {
		t.Fatal(err)
	}
	second, _ := os.ReadFile(filepath.Join(dir, ".claude", "settings.local.json"))
	if string(first) != string(second) {
		t.Fatalf("second run changed settings:\n%s\n---\n%s", first, second)
	}
}

func TestRunReplacesAKitHookAnEarlierRunWroteFromAQuotedPathWithSpaces(t *testing.T) {
	dir := t.TempDir()
	seedSettings(t, dir, `{"hooks":{"UserPromptSubmit":[{"matcher":"","hooks":[{"type":"command","command":"\"/Applications/My Tools/flmnt\" gate"}]}]}}`)
	if err := Run(Config{ServerURL: "u", ProjectID: "p", Dir: dir, GateCmd: "/new/bin/flmnt gate"}); err != nil {
		t.Fatal(err)
	}
	if got := hookCommands(t, dir, "UserPromptSubmit"); count(got, `"/Applications/My Tools/flmnt" gate`) != 0 || count(got, "/new/bin/flmnt gate") != 1 {
		t.Fatalf("UserPromptSubmit = %v", got)
	}
}

// writtenFiles is every file setup writes in dir, so a test can tell whether a run touched any of them.
func writtenFiles(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	for _, name := range []string{ProjectConfigFile, ".mcp.json", filepath.Join(".claude", "settings.local.json")} {
		out = append(out, filepath.Join(dir, name))
	}
	scripts, _ := HookScriptsDir()
	for _, sub := range []string{filepath.Join(dir, ".claude", "commands"), scripts} {
		entries, err := os.ReadDir(sub)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			out = append(out, filepath.Join(sub, e.Name()))
		}
	}
	return out
}

func TestRunKeepsTheTrailingNewlineOfAFileItRewrites(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".mcp.json"), []byte("{\n  \"mcpServers\": {}\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Run(Config{ServerURL: "u", ProjectID: "p", Dir: dir}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, ".mcp.json"))
	if !strings.HasSuffix(string(b), "}\n") || strings.HasSuffix(string(b), "\n\n") {
		t.Fatalf(".mcp.json lost its trailing newline:\n%q", b)
	}
}

func TestRunDoesNotGiveATrailingNewlineToAFileWithoutOne(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".mcp.json"), []byte(`{"mcpServers":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Run(Config{ServerURL: "u", ProjectID: "p", Dir: dir}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, ".mcp.json"))
	if strings.HasSuffix(string(b), "\n") {
		t.Fatalf(".mcp.json was given a trailing newline:\n%q", b)
	}
}

func TestRunWritesANewConfigFileWithoutATrailingNewline(t *testing.T) {
	dir := t.TempDir()
	if err := Run(Config{ServerURL: "u", ProjectID: "p", Dir: dir}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{ProjectConfigFile, ".mcp.json", filepath.Join(".claude", "settings.local.json")} {
		b, _ := os.ReadFile(filepath.Join(dir, name))
		if strings.HasSuffix(string(b), "\n") {
			t.Fatalf("new %s ends in a newline:\n%q", name, b)
		}
	}
}

func TestRunKeepsTheCRLFLineEndingsOfAFileItRewrites(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".mcp.json"), []byte("{\r\n  \"mcpServers\": {}\r\n}\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Run(Config{ServerURL: "u", ProjectID: "p", Dir: dir}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, ".mcp.json"))
	s := string(b)
	if strings.Count(s, "\n") != strings.Count(s, "\r\n") || !strings.HasSuffix(s, "}\r\n") {
		t.Fatalf(".mcp.json did not keep CRLF line endings:\n%q", b)
	}
}

func TestRunDoesNotRewriteAConfigFileWhoseBytesWouldNotChange(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".mcp.json"), []byte("{\n  \"x\": 1\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := Config{ServerURL: "u", ProjectID: "p", Dir: dir}
	if err := Run(cfg); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Hour).Truncate(time.Second)
	for _, name := range []string{ProjectConfigFile, ".mcp.json", filepath.Join(".claude", "settings.local.json")} {
		if err := os.Chtimes(filepath.Join(dir, name), past, past); err != nil {
			t.Fatal(err)
		}
	}
	if err := Run(cfg); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{ProjectConfigFile, ".mcp.json", filepath.Join(".claude", "settings.local.json")} {
		fi, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if !fi.ModTime().Equal(past) {
			t.Fatalf("%s was rewritten though its bytes did not change (mtime %v, want %v)", name, fi.ModTime(), past)
		}
	}
}

func TestRunDoesNotRewriteAnInstalledCommandOrHookScriptThatIsUnchanged(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{ServerURL: "u", ProjectID: "p", Dir: dir}
	if err := Run(cfg); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Hour).Truncate(time.Second)
	files := writtenFiles(t, dir)[3:]
	for _, f := range files {
		if err := os.Chtimes(f, past, past); err != nil {
			t.Fatal(err)
		}
	}
	if err := Run(cfg); err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		fi, err := os.Stat(f)
		if err != nil {
			t.Fatal(err)
		}
		if !fi.ModTime().Equal(past) {
			t.Fatalf("%s was rewritten though it did not change", f)
		}
	}
}
