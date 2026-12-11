package setup

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var outsideEntryName = regexp.MustCompile(`[^a-z0-9-]`)

// GuestEntryName is the .mcp.json entry a guest's setup writes for the host at origin: flmnt-<host>, the hostname
// with every character outside [a-z0-9-] replaced by "-", so it never takes this machine's own flmnt entry and
// each host keeps its own (GS-4, 4933b237).
func GuestEntryName(origin string) string {
	u, err := url.Parse(origin)
	host := origin
	if err == nil {
		host = u.Hostname()
	}
	return "flmnt-" + outsideEntryName.ReplaceAllString(strings.ToLower(host), "-")
}

// WriteGuest writes the guest's entry for the host at origin, `<origin>/c/<token>/mcp` (FLMNT-ADR-011, 2026-12-09),
// and grants its tools. Every other entry and setting is kept; .mcp.json is mode 0600, because the entry carries
// the connection's credential (GS-5; FLMNT-SEC-15). Nothing else of the kit is written (GS-3).
func WriteGuest(dir, origin, token string) error {
	name := GuestEntryName(origin)
	mcp := map[string]json.RawMessage{}
	mcpPath := filepath.Join(dir, ".mcp.json")
	if err := readJSONFile(mcpPath, &mcp); err != nil {
		return err
	}
	servers := map[string]json.RawMessage{}
	if raw, ok := mcp["mcpServers"]; ok {
		if err := json.Unmarshal(raw, &servers); err != nil {
			return fmt.Errorf("mcpServers is not an object: %w", err)
		}
	}
	entry, err := json.Marshal(map[string]string{"type": "http", "url": origin + "/c/" + token + "/mcp"})
	if err != nil {
		return err
	}
	servers[name] = entry
	document := map[string]any{}
	for k, v := range mcp {
		document[k] = v
	}
	document["mcpServers"] = servers
	if err := os.Chmod(mcpPath, 0o600); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := writeJSONMode(mcpPath, document, 0o600); err != nil {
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
	settings["permissions"] = allow(settings["permissions"], "mcp__"+name+"__*")
	if err := os.MkdirAll(filepath.Dir(settingsPath), 0o755); err != nil {
		return err
	}
	return writeJSON(settingsPath, settings)
}

func allow(existing any, tool string) map[string]any {
	out := map[string]any{}
	var list []any
	if m, ok := existing.(map[string]any); ok {
		for k, v := range m {
			out[k] = v
		}
		list, _ = m["allow"].([]any)
	}
	for _, a := range list {
		if a == tool {
			out["allow"] = list
			return out
		}
	}
	out["allow"] = append(list, tool)
	return out
}
