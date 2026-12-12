package cmd

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mmmnt/flmnt-cli/v2/internal/auth"
	"github.com/mmmnt/flmnt-cli/v2/internal/door"
	"github.com/spf13/cobra"
)

// runLocalWorkspaceArgs runs `flmnt workspace` against this machine's node (a loopback --server-url): the node-level
// door client (FW-2) is the fake door at gqlURL.
func runLocalWorkspaceArgs(t *testing.T, gqlURL string, args ...string) (string, error) {
	t.Helper()
	orig := newNodeDoorClient
	newNodeDoorClient = func(*cobra.Command) (*door.Client, error) { return door.New(gqlURL, "") }
	t.Cleanup(func() { newNodeDoorClient = orig })
	stdout, _, err := runWorkspaceArgs(t, "http://127.0.0.1:1/unused", append(args, "--server-url", "http://127.0.0.1:8000/mcp")...)
	return stdout, err
}

func localDoor(t *testing.T, answer func(query string, vars map[string]any) any) (string, *[]string) {
	t.Helper()
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q, v := decodeGQL(t, r)
		queries = append(queries, q)
		writeData(w, answer(q, v))
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/graphql", &queries
}

var fieldNotes = map[string]any{"id": "6f9619ff-8b86-4d11-b42d-00c04fc964ff", "name": "field notes", "by": "local_a", "at": "2026-11-01T00:00:00.000Z"}

// On this machine `workspace list` reads the node's own registry through listWorkspaces (MR-14, FW-2).
func TestLocalWorkspaceListReadsTheNodesRegistry(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	_ = auth.SaveConfig(auth.CLIConfig{ActiveWorkspaceID: "6f9619ff-8b86-4d11-b42d-00c04fc964ff"})
	url, queries := localDoor(t, func(string, map[string]any) any {
		return map[string]any{"listWorkspaces": map[string]any{"workspaces": []any{fieldNotes}}}
	})
	stdout, err := runLocalWorkspaceArgs(t, url, "list")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout, "* field notes") || !strings.Contains(stdout, "6f9619ff-8b86-4d11-b42d-00c04fc964ff") {
		t.Fatalf("list: %q", stdout)
	}
	if len(*queries) != 1 || !strings.Contains((*queries)[0], "listWorkspaces") {
		t.Fatalf("queries: %q", *queries)
	}
}

// On this machine `workspace create` registers through registerWorkspace and makes the minted id active (FW-1).
func TestLocalWorkspaceCreateRegistersAndSetsActive(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	url, _ := localDoor(t, func(string, map[string]any) any {
		return map[string]any{"registerWorkspace": map[string]any{"status": 201, "id": "6f9619ff-8b86-4d11-b42d-00c04fc964ff"}}
	})
	stdout, err := runLocalWorkspaceArgs(t, url, "create", "field notes")
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := auth.LoadConfig()
	if cfg.ActiveWorkspaceID != "6f9619ff-8b86-4d11-b42d-00c04fc964ff" || cfg.ActiveWorkspaceName != "field notes" {
		t.Fatalf("active: %+v (%q)", cfg, stdout)
	}
}

// On this machine `workspace rename` resolves the name through the node's registry and renames by id (FW-3).
func TestLocalWorkspaceRenameResolvesThenRenames(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var renamed map[string]any
	url, _ := localDoor(t, func(q string, v map[string]any) any {
		if strings.Contains(q, "renameWorkspace") {
			renamed = v
			return map[string]any{"renameWorkspace": map[string]any{"status": 201}}
		}
		return map[string]any{"listWorkspaces": map[string]any{"workspaces": []any{fieldNotes}}}
	})
	if _, err := runLocalWorkspaceArgs(t, url, "rename", "field notes", "research notes"); err != nil {
		t.Fatal(err)
	}
	if renamed["id"] != "6f9619ff-8b86-4d11-b42d-00c04fc964ff" || renamed["n"] != "research notes" {
		t.Fatalf("rename variables: %+v", renamed)
	}
}

// On this machine `workspace delete --yes` starts the deletion by id and clears an active workspace it deleted (FW-3).
func TestLocalWorkspaceDeleteStartsTheDeletionAndClearsActive(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	_ = auth.SaveConfig(auth.CLIConfig{ActiveWorkspaceID: "6f9619ff-8b86-4d11-b42d-00c04fc964ff", ActiveWorkspaceName: "field notes"})
	var deleted map[string]any
	url, _ := localDoor(t, func(q string, v map[string]any) any {
		if strings.Contains(q, "deleteWorkspace") {
			deleted = v
			return map[string]any{"deleteWorkspace": map[string]any{"status": 201}}
		}
		return map[string]any{"listWorkspaces": map[string]any{"workspaces": []any{fieldNotes}}}
	})
	if _, err := runLocalWorkspaceArgs(t, url, "delete", "field notes", "--yes"); err != nil {
		t.Fatal(err)
	}
	cfg, _ := auth.LoadConfig()
	if deleted["id"] != "6f9619ff-8b86-4d11-b42d-00c04fc964ff" || cfg.ActiveWorkspaceID != "" {
		t.Fatalf("deleted %+v, active %+v", deleted, cfg)
	}
}

// On this machine `workspace use` resolves the name through the node's registry and makes it active.
func TestLocalWorkspaceUseResolvesThroughTheNodesRegistry(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	url, _ := localDoor(t, func(string, map[string]any) any {
		return map[string]any{"listWorkspaces": map[string]any{"workspaces": []any{fieldNotes}}}
	})
	if _, err := runLocalWorkspaceArgs(t, url, "use", "field notes"); err != nil {
		t.Fatal(err)
	}
	cfg, _ := auth.LoadConfig()
	if cfg.ActiveWorkspaceID != "6f9619ff-8b86-4d11-b42d-00c04fc964ff" || cfg.ActiveWorkspaceName != "field notes" {
		t.Fatalf("active: %+v", cfg)
	}
}
