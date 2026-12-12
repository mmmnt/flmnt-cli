package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/mmmnt/flmnt-cli/v2/internal/identity"
)

func TestLocalUpHandsComposeTheHeldIdentitysSubAsTheNodesLocalIdentityAndWritesNoFile(t *testing.T) {
	stubIdentityRing(t)
	if err := identity.Save(identity.Identity{Sub: testLocalSub, CreatedAt: "2026-10-19T00:00:00Z", Salt: "s4lt"}); err != nil {
		t.Fatal(err)
	}
	volumes := t.TempDir()
	dump := composeEnv(t)
	if _, _, err := runLocalHarness(t, `{"compose_files":["compose.yaml"],"volumes_path":"`+volumes+`"}`, "up"); err != nil {
		t.Fatal(err)
	}
	raw := handed(t, dump)["FLMNT_SECRET_LOCAL_IDENTITY"]
	var got map[string]any
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatalf("FLMNT_SECRET_LOCAL_IDENTITY is not json: %q", raw)
	}
	if got["sub"] != testLocalSub || got["created_at"] != "2026-10-19T00:00:00Z" || got["salt"] != nil || got["history"] != nil {
		t.Fatalf("FLMNT_SECRET_LOCAL_IDENTITY holds %v, want the sub and created_at only", got)
	}
	if _, err := os.Stat(filepath.Join(volumes, "secrets", "flmnt-local-identity")); err == nil {
		t.Fatal("the local identity was written to a file")
	}
}
