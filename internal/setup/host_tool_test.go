package setup

import (
	"os"
	"path/filepath"
	"testing"
)

// A host's setup with a per-tool host credential (FLMNT-ADR-011 as amended 2026-12-12, MR-14) writes the flmnt entry
// as <host>/h/<credential>/mcp?workspace=<project_id>, and .mcp.json at mode 0600 because the entry carries it (GS-5).
func TestRunWritesThePerToolHostURLAt0600(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".mcp.json"), []byte(richMCPSeed), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := Config{ServerURL: "http://localhost:8000/mcp", ProjectID: "6f9619ff-8b86-4d11-b42d-00c04fc964ff", ProxyPort: 9876, Dir: dir, HostToolCredential: "tool-credential"}
	if err := Run(cfg); err != nil {
		t.Fatal(err)
	}
	s := readMCPServers(t, dir)
	if f := s["flmnt"]; f["url"] != "http://localhost:8000/h/tool-credential/mcp?workspace=6f9619ff-8b86-4d11-b42d-00c04fc964ff" || len(f) != 2 {
		t.Fatalf("flmnt entry: %v", f)
	}
	if s["atlassian"]["command"] != "uvx" {
		t.Fatalf("other servers not kept: %v", s)
	}
	st, err := os.Stat(filepath.Join(dir, ".mcp.json"))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf(".mcp.json mode: %v %v", st.Mode(), err)
	}
}
