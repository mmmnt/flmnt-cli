package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/mmmnt/flmnt-cli/v2/internal/identity"
)

func TestLocalUpWritesTheHeldIdentitysSubAsTheNodesLocalIdentitySecretAt0600(t *testing.T) {
	stubIdentityRing(t)
	if err := identity.Save(identity.Identity{Sub: testLocalSub, CreatedAt: "2026-10-19T00:00:00Z", Salt: "s4lt"}); err != nil {
		t.Fatal(err)
	}
	volumes := t.TempDir()
	if _, _, err := runLocalHarness(t, `{"compose_files":["compose.yaml"],"volumes_path":"`+volumes+`"}`, "up"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(volumes, "secrets", "flmnt-local-identity")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("%s is not json: %q", path, raw)
	}
	if got["sub"] != testLocalSub || got["created_at"] != "2026-10-19T00:00:00Z" || got["salt"] != nil || got["history"] != nil {
		t.Fatalf("%s holds %v, want the sub and created_at only", path, got)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Fatalf("%s is %v, want 0600", path, info.Mode().Perm())
	}
}
