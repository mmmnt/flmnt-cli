package cmd

import (
	"strings"
	"testing"

	"github.com/mmmnt/flmnt-cli/v2/internal/identity"
)

// hostWithCredential is a machine that has run `flmnt login --local`: its host credential held in an in-memory ring, an
// empty HOME and checkout, and the door at endpoint.
func hostWithCredential(t *testing.T, endpoint string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())
	t.Setenv("FLMNT_GRAPHQL_ENDPOINT", endpoint)
	stubIdentityRing(t)
	if _, _, err := identity.EnsureHostCredential(); err != nil {
		t.Fatal(err)
	}
}

/*
D2 (the v2.4.0 release candidate): a node of v0.2.0 serves no OAuth discovery, so the token `flmnt login --local` once
stored is refused "Unauthorized". Host setup resolves --project through the door as the workspace verbs do: a
connection token minted with the keychain's host credential, node-level (MR-14, FW-2), its url naming no workspace.
*/
func TestHostSetupLooksUpTheProjectWithTheNodeLevelConnectionToken(t *testing.T) {
	endpoint, got := fakeRouter(t, lookupLabBook)
	hostWithCredential(t, endpoint)
	id, _, err := resolveSetupProject(setupCommandFor(t, "http://127.0.0.1:8000/mcp"), "lab book")
	if err != nil || id != "6f9619ff-8b86-4d11-b42d-00c04fc964ff" {
		t.Fatalf("%q %v", id, err)
	}
	tokens := *tokenSends[endpoint]
	if len(tokens) != 1 || len(*got) != 1 || (*got)[0].Auth != "Bearer token-1" {
		t.Fatalf("the lookup was not sent with the connection token: %d tokens, %+v", len(tokens), *got)
	}
	if target := tokens[0].Variables["t"].(string); !strings.HasPrefix(target, "/h/") || strings.Contains(target, "workspace=") {
		t.Fatal("the lookup's token is not node-level")
	}
}

// D2: Claude Code's per-tool credential is opened node-level too: openHostConnection names its workspace as an
// argument, and asks node:host alone.
func TestHostSetupOpensTheToolsCredentialWithTheNodeLevelConnectionToken(t *testing.T) {
	endpoint, got := fakeRouter(t, `{"data":{"openHostConnection":{"status":201,"connectionId":"bdd73226-2feb-4e95-a8ef-e333b266f103","token":"tool-credential"}}}`)
	hostWithCredential(t, endpoint)
	cred, err := openHostToolCredential(setupCommandFor(t, "http://127.0.0.1:8000/mcp"), "6f9619ff-8b86-4d11-b42d-00c04fc964ff")
	if err != nil || cred != "tool-credential" || len(*got) != 1 || (*got)[0].Variables["w"] != "6f9619ff-8b86-4d11-b42d-00c04fc964ff" {
		t.Fatalf("%q %v %+v", cred, err, *got)
	}
	tokens := *tokenSends[endpoint]
	if len(tokens) != 1 {
		t.Fatalf("token requests: %d", len(tokens))
	}
	if target := tokens[0].Variables["t"].(string); strings.Contains(target, "workspace=") {
		t.Fatal("the open's token is not node-level")
	}
}
