package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// noProjectID removes the checkout's .flmnt.json, so nothing but --workspace names a workspace.
func noProjectID(dir string) { _ = os.Remove(filepath.Join(dir, ".flmnt.json")) }

/*
D3 (the v2.4.0 release candidate): `connection invite --workspace <name>` in a checkout that declares no project_id

	resolved nothing and failed with "no workspace for the connection token". The name is looked up with the node-level
	token, and the invite's own token names the id it resolved to. Every --workspace flag resolves through the same
	lookup (doorWorkspace), so the role and delete verbs and local parity and progress are covered with it.
*/
func TestInviteResolvesAWorkspaceNameWithNoProjectIDDeclared(t *testing.T) {
	endpoint, _ := fakeRouter(t, lookupLabBook, inviteMinted)
	out, stderr, err := runDoorVerbWith(t, noProjectID, "", "connection", "invite", "--workspace", "lab book", "--graphql-endpoint", endpoint)
	if err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	if !strings.Contains(out, "Code: QQBK4-9HFXD-Q9AA7-FWCSV") {
		t.Fatalf("out: %s", out)
	}
	tokens := *tokenSends[endpoint]
	if len(tokens) != 2 {
		t.Fatalf("token requests: %d", len(tokens))
	}
	if target := tokens[0].Variables["t"].(string); strings.Contains(target, "workspace=") {
		t.Fatalf("the lookup's token names a workspace: %s", target)
	}
	if target := tokens[1].Variables["t"].(string); !strings.HasSuffix(target, "&workspace=6f9619ff-8b86-4d11-b42d-00c04fc964ff") {
		t.Fatalf("the invite's token does not name the resolved workspace: %s", target)
	}
}
