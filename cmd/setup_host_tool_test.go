package cmd

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/mmmnt/flmnt-cli/v2/internal/door"
	"github.com/spf13/cobra"
)

func stubHostToolClient(t *testing.T, endpoint string) *[]string {
	t.Helper()
	var workspaces []string
	orig := newHostToolClient
	newHostToolClient = func(_ *cobra.Command, workspace string) (*door.Client, error) {
		workspaces = append(workspaces, workspace)
		return door.New(endpoint, "")
	}
	t.Cleanup(func() { newHostToolClient = orig })
	return &workspaces
}

// A host's setup (a loopback server) opens the per-tool host credential for Claude Code in the checkout's workspace
// through openHostConnection (MR-14, FLMNT-SPEC-PRV-016), its token naming that workspace.
func TestHostSetupOpensClaudeCodesCredentialInTheProject(t *testing.T) {
	endpoint, got := fakeRouter(t, `{"data":{"openHostConnection":{"status":201,"connectionId":"bdd73226-2feb-4e95-a8ef-e333b266f103","token":"tool-credential"}}}`)
	t.Chdir(t.TempDir())
	workspaces := stubHostToolClient(t, endpoint)
	cred, err := openHostToolCredential(setupCommandFor(t, "http://127.0.0.1:8000/mcp"), "6f9619ff-8b86-4d11-b42d-00c04fc964ff")
	if err != nil || cred != "tool-credential" {
		t.Fatalf("%q %v", cred, err)
	}
	if len(*got) != 1 || (*got)[0].Variables["t"] != "claude-code" || (*got)[0].Variables["w"] != "6f9619ff-8b86-4d11-b42d-00c04fc964ff" {
		t.Fatalf("sent: %+v", *got)
	}
	if len(*workspaces) != 1 || (*workspaces)[0] != "6f9619ff-8b86-4d11-b42d-00c04fc964ff" {
		t.Fatalf("token workspace: %q", *workspaces)
	}
}

// A hosted setup opens nothing: its entry stays the OAuth url.
func TestHostedSetupOpensNoHostCredential(t *testing.T) {
	endpoint, got := fakeRouter(t, `{}`)
	stubHostToolClient(t, endpoint)
	cred, err := openHostToolCredential(setupCommandFor(t, "https://mcp.production.flmnt.ai/mcp"), "6f9619ff-8b86-4d11-b42d-00c04fc964ff")
	if err != nil || cred != "" || len(*got) != 0 {
		t.Fatalf("%q %v %+v", cred, err, *got)
	}
}

// A checkout whose .mcp.json git tracks is refused before any credential is opened: the entry would carry it into
// the repository (GS-5, 4933b237).
func TestHostSetupRefusesATrackedMCPJSONBeforeOpeningAnything(t *testing.T) {
	endpoint, got := fakeRouter(t, `{"data":{"openHostConnection":{"status":201,"connectionId":"c","token":"t"}}}`)
	dir := t.TempDir()
	t.Chdir(dir)
	for _, args := range [][]string{{"init", "-q"}, {"add", ".mcp.json"}} {
		if args[0] == "add" {
			if err := os.WriteFile(".mcp.json", []byte(`{}`), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	stubHostToolClient(t, endpoint)
	_, err := openHostToolCredential(setupCommandFor(t, "http://127.0.0.1:8000/mcp"), "6f9619ff-8b86-4d11-b42d-00c04fc964ff")
	if err == nil || !strings.Contains(err.Error(), ".mcp.json") || len(*got) != 0 {
		t.Fatalf("expected the refusal and nothing sent, got %v %+v", err, *got)
	}
}

// openHostConnection's refusal passes through with its code and remedy.
func TestHostSetupPassesTheOpensRefusalThrough(t *testing.T) {
	endpoint, _ := fakeRouter(t, notFound)
	t.Chdir(t.TempDir())
	stubHostToolClient(t, endpoint)
	if _, err := openHostToolCredential(setupCommandFor(t, "http://127.0.0.1:8000/mcp"), "6f9619ff-8b86-4d11-b42d-00c04fc964ff"); err == nil || !strings.Contains(err.Error(), "WORKSPACE_NOT_FOUND") {
		t.Fatalf("expected the refusal, got %v", err)
	}
}
