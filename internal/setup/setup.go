package setup

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	neturl "net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/mmmnt/flmnt-cli/v2/internal/home"
)

type Config struct {
	ServerURL   string
	ProjectID   string // per-repo flmnt project written to the repo config (optional)
	ProjectName string // the workspace's human name, so a reader is never shown a bare UUID
	// CorpusProject is the workspace holding the doctrine corpus, which is NOT the workspace this repo
	// records into. Empty means this repo has no corpus and no SessionStart refresh is wired.
	CorpusProject string
	ProxyPort     int
	GateCmd       string // UserPromptSubmit: context-recency nudge (default: "flmnt gate")
	// SessionStartCmd makes sure the session's keyframe stream exists and names it (default: "flmnt session-start").
	SessionStartCmd string
	BriefCmd        string // SessionStart: inject the project's reasoning state (default: "flmnt brief")
	DeriveCmd       string // Stop: derive + import the finished session (default: "flmnt derive --hook")
	Dir             string // project root; defaults to cwd
	Proxy           bool   // when true, wire the local-proxy entry instead of the direct OAuth entry
	// HostToolCredential is the per-tool host credential a host's setup opened for this checkout's tool
	// (FLMNT-SPEC-PRV-016, MR-14). Set, the flmnt entry is <host>/h/<credential>/mcp?workspace=<project_id> and
	// .mcp.json is written at mode 0600, because the entry carries it (GS-5; FLMNT-SEC-15).
	HostToolCredential string
}

// ProjectConfigFile is the checkout's flmnt configuration. LegacyProjectConfigFile is the name it had
// before the product was flmnt; a checkout that still holds only that file keeps working.
const (
	ProjectConfigFile       = ".flmnt.json"
	LegacyProjectConfigFile = ".quorum.json"
)

type ProjectConfig struct {
	ServerURL string `json:"server_url"`
	ProjectID string `json:"project_id,omitempty"` // per-repo flmnt project; derive/brief scope to it
	// ProjectName is what a person calls that workspace. The id is what every command resolves; this
	// exists so nothing has to show a bare UUID. Absent in a repo set up before it existed, which is
	// why every reader falls back to the id rather than treating "" as the name.
	ProjectName string `json:"project_name,omitempty"`
	// CorpusProject is the workspace whose DOC-NODE documents `flmnt corpus` renders into this repo.
	// Separate from ProjectID because doctrine and a project's own memory are different workspaces.
	CorpusProject string `json:"corpus_project,omitempty"`
	// LocalGraphQLEndpoint is where the checkout's local flmnt publishes its router. A local server
	// has no OAuth discovery to advertise it, so the checkout declares it here; setup preserves it.
	LocalGraphQLEndpoint string `json:"local_graphql_endpoint,omitempty"`
	// VolumesPath is where the local node keeps every store's data on the host (default ~/.flmnt/volumes,
	// read by the harness that starts the node); setup preserves it.
	VolumesPath string `json:"volumes_path,omitempty"`
	// ExportsPath is the folder the local node writes archives to (default ~/.flmnt/exports; FLMNT-ADR-013 amendment
	// of 2026-12-17, X1), bound into core by `flmnt local up`; setup preserves it.
	ExportsPath string `json:"exports_path,omitempty"`
	// ComposeFiles are the checkout's compose files, stacked in order on flmnt's baseline harness by
	// `flmnt local`; EnvFile is the env file compose reads with them. Both relative to the checkout.
	ComposeFiles []string `json:"compose_files,omitempty"`
	EnvFile      string   `json:"env_file,omitempty"`
}

// The two .mcp.json server entries `setup` can manage:
//   - directServerName: a direct HTTP entry to the remote MCP. Default. Claude Code (and any
//     OAuth-capable client) authenticates itself via the MCP OAuth flow — no local process.
//   - proxyServerName: a localhost entry served by `flmnt proxy`, which injects the bearer from
//     `flmnt login`. Opt-in (--proxy) for clients/environments that can't do OAuth (CI, headless,
//     non-OAuth MCP clients).
//
// Distinct names so setup never collides with a user's own `quorum` server.
const (
	directServerName = "flmnt"
	proxyServerName  = "flmnt-proxy"
)

type hookEntry struct {
	Type    string `json:"type"`
	Command string `json:"command"`
}

type hookMatcher struct {
	Matcher string      `json:"matcher"`
	Hooks   []hookEntry `json:"hooks"`
}

// legacyHookScriptsRel is where setup wrote the bundled .sh nudges/gates in each checkout before G-2 (flmnt decision
// ac216ce8): a rerun removes its own scripts from there and recognises the hooks that named them.
const legacyHookScriptsRel = ".claude/flmnt-hooks"

// HookScriptsDir is where setup writes the bundled .sh nudges/gates, once per machine (G-2, flmnt decision ac216ce8;
// "anything flmnt generates is scoped to ~/.flmnt/", bd77fa7c): ~/.flmnt/hooks. Every checkout's settings name them
// there by absolute path, so a newer CLI's setup updates the hooks for all of them.
func HookScriptsDir() (string, error) {
	dir, err := home.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "hooks"), nil
}

// kitTools is the flmnt MCP read/write surface the hook map + slash commands drive. setup grants them
// in settings.local.json so the nudged tool calls don't each prompt for permission.
var kitTools = []string{
	"mcp__flmnt__list_streams", "mcp__flmnt__get_stream_metadata", "mcp__flmnt__peek_stream",
	"mcp__flmnt__slice_events", "mcp__flmnt__search_events", "mcp__flmnt__get_graph_neighborhood",
	"mcp__flmnt__read_keyframe", "mcp__flmnt__read_plan", "mcp__flmnt__get_hydration_status",
	"mcp__flmnt__materialize_context", "mcp__flmnt__query_context", "mcp__flmnt__write_keyframe",
	"mcp__flmnt__record_decision", "mcp__flmnt__record_operational_decision",
	"mcp__flmnt__record_exploration", "mcp__flmnt__record_supersession",
	"mcp__flmnt__record_attestation", "mcp__flmnt__record_metric", "mcp__flmnt__record_plan",
	"mcp__flmnt__record_mistake", "mcp__flmnt__create_stream",
}

// CheckConfigs parses every configuration file setup rewrites in dir, so a caller can stop on a file it cannot read
// before doing anything else.
func CheckConfigs(dir string) error {
	if _, err := readProjectConfigs(dir); err != nil {
		return err
	}
	if err := readJSONFile(filepath.Join(dir, ".mcp.json"), &map[string]json.RawMessage{}); err != nil {
		return err
	}
	settingsPath := filepath.Join(dir, ".claude", "settings.local.json")
	settings := map[string]any{}
	if err := readJSONFile(settingsPath, &settings); err != nil {
		return err
	}
	_, err := mergeHooks(settingsPath, settings["hooks"], Config{})
	return err
}

func Run(cfg Config) error {
	dir := cfg.Dir
	if dir == "" {
		var err error
		dir, err = os.Getwd()
		if err != nil {
			return err
		}
	}

	project, err := readProjectConfigs(dir)
	if err != nil {
		return err
	}
	mcp := map[string]json.RawMessage{}
	if err := readJSONFile(filepath.Join(dir, ".mcp.json"), &mcp); err != nil {
		return err
	}
	settings := map[string]any{}
	settingsPath := filepath.Join(dir, ".claude", "settings.local.json")
	if err := readJSONFile(settingsPath, &settings); err != nil {
		return err
	}
	if settings == nil {
		settings = map[string]any{}
	}
	hooks, err := mergeHooks(settingsPath, settings["hooks"], cfg)
	if err != nil {
		return err
	}
	settings["hooks"] = hooks
	if err := writeProjectConfig(dir, cfg, project); err != nil {
		return fmt.Errorf("writing %s: %w", ProjectConfigFile, err)
	}
	if err := writeMCPJSON(dir, cfg, mcp); err != nil {
		return fmt.Errorf("writing .mcp.json: %w", err)
	}
	if err := writeHookScripts(); err != nil {
		return fmt.Errorf("writing hook scripts: %w", err)
	}
	if err := removeLegacyHookScripts(dir); err != nil {
		return fmt.Errorf("removing the old hook scripts: %w", err)
	}
	if err := writeCommands(dir); err != nil {
		return fmt.Errorf("writing slash commands: %w", err)
	}
	if err := writeSettingsLocalJSON(dir, cfg, settings); err != nil {
		return fmt.Errorf("writing settings.local.json: %w", err)
	}
	return nil
}

func writeProjectConfig(dir string, cfg Config, existing map[string]json.RawMessage) error {
	pc := ProjectConfig{ServerURL: cfg.ServerURL, ProjectID: cfg.ProjectID, ProjectName: cfg.ProjectName, CorpusProject: cfg.CorpusProject}
	var kept ProjectConfig
	if b, err := json.Marshal(existing); err == nil && json.Unmarshal(b, &kept) == nil {
		pc.LocalGraphQLEndpoint = kept.LocalGraphQLEndpoint
		pc.VolumesPath = kept.VolumesPath
		pc.ExportsPath = kept.ExportsPath
		pc.ComposeFiles = kept.ComposeFiles
		pc.EnvFile = kept.EnvFile
	}
	return writeJSON(filepath.Join(dir, ProjectConfigFile), mergeUnowned(existing, pc))
}

// readProjectConfigs parses the checkout's existing configuration (the former name first, then the current one over
// it) before anything is written, so a rewrite carries every key it held. A file that does not parse stops setup with
// its position, and nothing is written.
func readProjectConfigs(dir string) (map[string]json.RawMessage, error) {
	out := map[string]json.RawMessage{}
	for _, name := range []string{LegacyProjectConfigFile, ProjectConfigFile} {
		if err := readJSONFile(filepath.Join(dir, name), &out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// readJSONFile decodes path into v; an absent file leaves v as it was.
func readJSONFile(path string, v any) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return parseError(path, data, err)
	}
	return nil
}

func parseError(path string, data []byte, err error) error {
	var offset int64
	var syntax *json.SyntaxError
	var typed *json.UnmarshalTypeError
	switch {
	case errors.As(err, &syntax):
		offset = syntax.Offset
	case errors.As(err, &typed):
		offset = typed.Offset
	default:
		return fmt.Errorf("%s cannot be read: %v; fix it and run setup again (nothing was written)", path, err)
	}
	line, column := 1, 1
	for _, c := range data[:min(int(offset), len(data))] {
		if c == '\n' {
			line, column = line+1, 1
		} else {
			column++
		}
	}
	return fmt.Errorf("%s is not valid JSON at line %d, column %d: %v; fix it and run setup again (nothing was written)", path, line, column, err)
}

// mergeUnowned is pc with every key of the checkout's existing configuration that ProjectConfig does not own carried
// over as it was, so an entry another tool keeps in .flmnt.json survives a rewrite.
func mergeUnowned(existing map[string]json.RawMessage, pc ProjectConfig) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	for k, v := range existing {
		out[k] = v
	}
	owned, _ := json.Marshal(pc)
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(owned, &fields)
	for _, k := range ownedKeys() {
		delete(out, k)
	}
	for k, v := range fields {
		out[k] = v
	}
	return out
}

func ownedKeys() []string {
	t := reflect.TypeOf(ProjectConfig{})
	keys := make([]string, 0, t.NumField())
	for i := 0; i < t.NumField(); i++ {
		keys = append(keys, strings.Split(t.Field(i).Tag.Get("json"), ",")[0])
	}
	return keys
}

// UsesLegacyProjectConfig reports a checkout whose configuration still carries the former name alone.
func UsesLegacyProjectConfig(dir string) bool {
	_, current := os.Stat(filepath.Join(dir, ProjectConfigFile))
	_, legacy := os.Stat(filepath.Join(dir, LegacyProjectConfigFile))
	return errors.Is(current, fs.ErrNotExist) && legacy == nil
}

func LoadProjectConfig(dir string) (*ProjectConfig, error) {
	if dir == "" {
		var err error
		dir, err = os.Getwd()
		if err != nil {
			return nil, err
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, ProjectConfigFile))
	if errors.Is(err, fs.ErrNotExist) {
		data, err = os.ReadFile(filepath.Join(dir, LegacyProjectConfigFile))
	}
	if err != nil {
		return nil, err
	}
	var pc ProjectConfig
	if err := json.Unmarshal(data, &pc); err != nil {
		return nil, err
	}
	return &pc, nil
}

// writeMCPJSON writes/updates ONLY the one server entry `setup` manages — the direct `flmnt`
// entry by default, or the `flmnt-proxy` localhost entry under --proxy — and preserves every
// OTHER server VERBATIM. Entries are carried as json.RawMessage so a stdio server's
// command/args/env and an http server's headers/headersHelper survive untouched (the old
// {type,url} round-trip silently dropped them).
//
// Default (direct) mode also drops a stale setup-written `flmnt-proxy` entry so switching off
// --proxy doesn't leave a dead duplicate connection. `flmnt-proxy` is a setup-only name, so
// removing it never touches a user's own server. The `flmnt` entry itself is rewritten no matter
// what it held — a loopback URL or a headersHelper included (founder ruling).
func writeMCPJSON(dir string, cfg Config, document map[string]json.RawMessage) error {
	path := filepath.Join(dir, ".mcp.json")

	managed, entry, err := managedServer(cfg)
	if err != nil {
		return err
	}

	existing := map[string]json.RawMessage{}
	if raw, ok := document["mcpServers"]; ok {
		if err := json.Unmarshal(raw, &existing); err != nil {
			return fmt.Errorf("mcpServers is not an object: %w", err)
		}
	}
	servers := map[string]json.RawMessage{}
	for k, v := range existing {
		if k == managed {
			continue // we rewrite this one below
		}
		if !cfg.Proxy && k == proxyServerName {
			continue // direct mode cleans up a stale setup-managed proxy entry
		}
		servers[k] = v // preserve verbatim
	}
	servers[managed] = entry

	out := map[string]any{}
	for k, v := range document {
		out[k] = v
	}
	out["mcpServers"] = servers
	if cfg.HostToolCredential != "" && !cfg.Proxy {
		if err := os.Chmod(path, 0o600); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return writeJSONMode(path, out, 0o600)
	}
	return writeJSON(path, out)
}

// managedServer returns the name and JSON of the single entry setup manages for this mode.
func managedServer(cfg Config) (string, json.RawMessage, error) {
	name := directServerName
	url := cfg.ServerURL
	if cfg.Proxy {
		name = proxyServerName
		url = fmt.Sprintf("http://localhost:%d/mcp", cfg.ProxyPort)
	} else if cfg.HostToolCredential != "" {
		url = strings.TrimSuffix(strings.TrimSuffix(cfg.ServerURL, "/"), "/mcp") + "/h/" + cfg.HostToolCredential + "/mcp?workspace=" + neturl.QueryEscape(cfg.ProjectID)
	}
	entry, err := json.Marshal(map[string]string{"type": "http", "url": url})
	return name, entry, err
}

// writeCommands materializes the embedded slash-command catalog into .claude/commands/.
func writeCommands(dir string) error {
	return writeEmbeddedDir("assets/commands", filepath.Join(dir, ".claude", "commands"), 0644)
}

// writeHookScripts materializes the embedded nudge/gate scripts into ~/.flmnt/hooks/: the folder 0700, each script
// 0755.
func writeHookScripts() error {
	dst, err := HookScriptsDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dst, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(dst, 0o700); err != nil {
		return err
	}
	return writeEmbeddedDir("assets/hooks", dst, 0755)
}

// removeLegacyHookScripts takes out of the checkout's .claude/flmnt-hooks/ the files an earlier setup wrote there,
// recognised by the embedded scripts' names, and leaves any other file. The folder goes too once it is empty.
func removeLegacyHookScripts(dir string) error {
	old := filepath.Join(dir, legacyHookScriptsRel)
	entries, err := assets.ReadDir("assets/hooks")
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := os.Remove(filepath.Join(old, e.Name())); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if left, err := os.ReadDir(old); err == nil && len(left) == 0 {
		return os.Remove(old)
	}
	return nil
}

func writeEmbeddedDir(srcDir, dstDir string, mode os.FileMode) error {
	if err := os.MkdirAll(dstDir, 0755); err != nil {
		return err
	}
	entries, err := assets.ReadDir(srcDir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		b, err := assets.ReadFile(srcDir + "/" + e.Name())
		if err != nil {
			return err
		}
		if err := writeIfChanged(filepath.Join(dstDir, e.Name()), b, mode); err != nil {
			return err
		}
	}
	return nil
}

func orDefault(v, def string) string {
	if strings.TrimSpace(v) != "" {
		return v
	}
	return def
}

// buildHooks is the full automation-kit lifecycle map: cross-platform flmnt CLI commands for the
// read/write/derive/metric/sync moments, plus the bundled .sh nudges/gates named by their
// absolute path under ~/.flmnt/hooks. `|| true` keeps best-effort CLI hooks from ever failing a session.
func buildHooks(cfg Config) map[string][]hookMatcher {
	brief := orDefault(cfg.BriefCmd, "flmnt brief")
	gate := orDefault(cfg.GateCmd, "flmnt gate")
	derive := orDefault(cfg.DeriveCmd, "flmnt derive --hook")
	scripts, _ := HookScriptsDir()
	script := func(name string) hookEntry {
		return hookEntry{Type: "command", Command: `"` + filepath.Join(scripts, name) + `"`}
	}
	cmd := func(c string) hookEntry { return hookEntry{Type: "command", Command: c} }
	// The corpus refresh is wired only for a repo that HAS a corpus. Wiring it everywhere would add a
	// round-trip to every session start that can only ever render nothing.
	sessionStart := []hookEntry{cmd(orDefault(cfg.SessionStartCmd, "flmnt session-start")), cmd(brief), cmd("flmnt health || true")}
	if cfg.CorpusProject != "" {
		sessionStart = append(sessionStart, cmd("flmnt corpus --hook --project "+cfg.CorpusProject))
	}
	return map[string][]hookMatcher{
		"SessionStart": {{Matcher: "", Hooks: sessionStart}},
		"UserPromptSubmit": {{Matcher: "", Hooks: []hookEntry{
			cmd(gate),
			script("mistake-capture-reminder.sh"),
			script("plan-detection.sh"),
			script("supersession-detect.sh"),
			script("mcp-search-reminder.sh"),
		}}},
		"PreToolUse":   {{Matcher: "mcp__flmnt__record_decision", Hooks: []hookEntry{script("causal-ref-gate.sh")}}},
		"PostToolUse":  {{Matcher: "Bash", Hooks: []hookEntry{cmd("flmnt record-metric --hook")}}},
		"PreCompact":   {{Matcher: "", Hooks: []hookEntry{script("precompact-checkpoint.sh"), cmd("flmnt derive --write || true")}}},
		"SubagentStop": {{Matcher: "", Hooks: []hookEntry{cmd("flmnt derive --hook || true")}}},
		"Stop":         {{Matcher: "", Hooks: []hookEntry{cmd(derive)}}},
		"SessionEnd":   {{Matcher: "", Hooks: []hookEntry{cmd("flmnt derive --write || true"), cmd("flmnt sync push || true")}}},
	}
}

// hookEvents is the order the kit's events are written in, so a rewrite is byte-identical.
var hookEvents = []string{"SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse", "PreCompact", "SubagentStop", "Stop", "SessionEnd"}

// mergeHooks is the settings' hook map with the kit's hooks in place of the ones an earlier setup wrote,
// and every other hook kept as it was. A hook is the kit's when it is a command this run writes, runs one
// of the kit's scripts in .claude/flmnt-hooks, or runs the flmnt CLI (any install path, so an earlier
// setup's binary path is replaced) with exactly the subcommand and arguments a kit command carries. A
// user's own `flmnt …` hook with other arguments is not the kit's and is kept. A hooks value that is not
// a hook map stops setup, naming the file and the event, before anything is written.
func mergeHooks(path string, existing any, cfg Config) (map[string]any, error) {
	kit := buildHooks(cfg)
	owned := map[string]bool{}
	kitArgs := map[string]bool{}
	for _, groups := range kit {
		for _, g := range groups {
			for _, h := range g.Hooks {
				owned[h.Command] = true
				if args, ok := flmntArgs(h.Command); ok {
					kitArgs[args] = true
				}
			}
		}
	}
	isKit := func(command string) bool {
		if owned[command] || strings.Contains(command, legacyHookScriptsRel+"/") {
			return true
		}
		args, ok := flmntArgs(command)
		return ok && kitArgs[args]
	}

	out := map[string]any{}
	var current map[string]any
	if existing != nil {
		m, ok := existing.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s: hooks is not an object; fix it and run setup again (nothing was written)", path)
		}
		current = m
	}
	for _, ev := range hookEvents {
		var groups []any
		for _, g := range kit[ev] {
			groups = append(groups, g)
		}
		kept, err := keptGroups(path, ev, current[ev], isKit)
		if err != nil {
			return nil, err
		}
		out[ev] = append(groups, kept...)
	}
	for ev, v := range current {
		if _, isKitEvent := kit[ev]; isKitEvent {
			continue
		}
		kept, err := keptGroups(path, ev, v, isKit)
		if err != nil {
			return nil, err
		}
		if len(kept) > 0 {
			out[ev] = kept
		}
	}
	return out, nil
}

// keptGroups is an event's matcher groups with the kit's hooks taken out; a group left empty is dropped.
func keptGroups(path, event string, v any, isKit func(string) bool) ([]any, error) {
	if v == nil {
		return nil, nil
	}
	bad := fmt.Errorf("%s: hooks.%s is not a list of matcher groups; fix it and run setup again (nothing was written)", path, event)
	groups, ok := v.([]any)
	if !ok {
		return nil, bad
	}
	var kept []any
	for _, g := range groups {
		group, ok := g.(map[string]any)
		if !ok {
			return nil, bad
		}
		entries, ok := group["hooks"].([]any)
		if !ok {
			return nil, bad
		}
		var keep []any
		for _, e := range entries {
			entry, ok := e.(map[string]any)
			if !ok {
				return nil, bad
			}
			if c, _ := entry["command"].(string); c != "" && isKit(c) {
				continue
			}
			keep = append(keep, entry)
		}
		if len(keep) == 0 {
			continue
		}
		copied := map[string]any{}
		for k, val := range group {
			copied[k] = val
		}
		copied["hooks"] = keep
		kept = append(kept, copied)
	}
	return kept, nil
}

// flmntArgs is what follows the program of a command whose program is the flmnt CLI, wherever it is
// installed (a quoted path may hold spaces), with its whitespace normalised; ok is false for any other program.
func flmntArgs(command string) (string, bool) {
	command = strings.TrimSpace(command)
	var program, rest string
	if q := command[:min(1, len(command))]; q == `"` || q == "'" {
		end := strings.Index(command[1:], q)
		if end < 0 {
			return "", false
		}
		program, rest = command[1:end+1], command[end+2:]
	} else {
		program, rest, _ = strings.Cut(command, " ")
	}
	name := filepath.Base(program)
	if name != "flmnt" && name != "flmnt.exe" {
		return "", false
	}
	return strings.Join(strings.Fields(rest), " "), true
}

// mergePermissions unions the kit's tool allow-list into any existing permissions, preserving the
// user's other allow entries + deny/ask keys.
func mergePermissions(existing any) map[string]any {
	out := map[string]any{}
	seen := map[string]bool{}
	var allow []string
	if m, ok := existing.(map[string]any); ok {
		for k, v := range m {
			out[k] = v
		}
		if raw, ok := m["allow"].([]any); ok {
			for _, a := range raw {
				if s, ok := a.(string); ok && !seen[s] {
					seen[s] = true
					allow = append(allow, s)
				}
			}
		}
	}
	for _, t := range kitTools {
		if !seen[t] {
			seen[t] = true
			allow = append(allow, t)
		}
	}
	out["allow"] = allow
	return out
}

func writeSettingsLocalJSON(dir string, cfg Config, current map[string]any) error {
	claudeDir := filepath.Join(dir, ".claude")
	if err := os.MkdirAll(claudeDir, 0755); err != nil {
		return err
	}
	path := filepath.Join(claudeDir, "settings.local.json")

	// Start from the existing settings (unmanaged keys like enabledMcpjsonServers kept, the hook map already
	// merged by Run), then set the merged permission allow-list.
	if current == nil {
		current = map[string]any{}
	}
	current["permissions"] = mergePermissions(current["permissions"])
	return writeJSON(path, current)
}

// writeJSON writes v to path in the file's own conventions: an existing file keeps its line endings
// (CRLF stays CRLF) and its trailing newline, or its lack of one; a new file has none. A file whose
// bytes would not change is not written at all.
func writeJSON(path string, v any) error {
	return writeJSONMode(path, v, 0644)
}

// writeJSONMode is writeJSON with the mode a new file is created with.
func writeJSONMode(path string, v any, mode os.FileMode) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	current, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err == nil {
		eol := []byte("\n")
		if bytes.Contains(current, []byte("\r\n")) {
			eol = []byte("\r\n")
			data = bytes.ReplaceAll(data, []byte("\n"), eol)
		}
		if bytes.HasSuffix(current, []byte("\n")) {
			data = append(data, eol...)
		}
	}
	return writeIfChanged(path, data, mode)
}

// writeIfChanged writes data to path unless the file already holds exactly those bytes.
func writeIfChanged(path string, data []byte, mode os.FileMode) error {
	if current, err := os.ReadFile(path); err == nil && bytes.Equal(current, data) {
		return nil
	}
	return os.WriteFile(path, data, mode)
}

// CommandCount is the number of slash commands the kit installs, read from the catalog itself so a
// command added or removed never leaves a hand-counted number behind.
func CommandCount() int {
	entries, err := assets.ReadDir("assets/commands")
	if err != nil {
		return 0
	}
	return len(entries)
}
