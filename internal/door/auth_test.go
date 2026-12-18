package door

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A node-level client (FW-2, flmnt decision baf7315c) asks for its token with the host credential and no workspace: a
// fresh node has none to name, and core signs it node:host and workspaces:all alone.
func TestANodeLevelClientAsksForItsTokenNamingNoWorkspace(t *testing.T) {
	var targets []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var s seen
		_ = json.NewDecoder(r.Body).Decode(&s)
		if strings.Contains(s.Query, "issueConnectionToken") {
			targets = append(targets, s.Variables["t"].(string))
			_, _ = io.WriteString(w, `{"data":{"issueConnectionToken":{"token":"a.b.c"}}}`)
			return
		}
		_, _ = io.WriteString(w, `{"data":{"listWorkspaces":{"workspaces":[]}}}`)
	}))
	t.Cleanup(srv.Close)
	c, err := NewAuthenticated(srv.URL+"/graphql", Auth{Credential: "master", Host: "127.0.0.1:8000", NodeLevel: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListWorkspaces(); err != nil {
		t.Fatal(err)
	}
	if len(targets) != 1 || targets[0] != "/h/master/mcp?client=flmnt-cli" {
		t.Fatalf("token targets: %q", targets)
	}
}

// D3 (the v2.4.0 release candidate): a name is resolved before any workspace is known, so workspaceLookup, which asks
// node:host alone, is sent with the node-level token; a client that names no workspace still resolves one.
func TestLookupWorkspaceIsSentWithTheNodeLevelToken(t *testing.T) {
	for _, workspace := range []string{"", "a3bb189e-8bf9-4888-9912-ace4e6543002"} {
		var targets []string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var s seen
			_ = json.NewDecoder(r.Body).Decode(&s)
			if strings.Contains(s.Query, "issueConnectionToken") {
				targets = append(targets, s.Variables["t"].(string))
				_, _ = io.WriteString(w, `{"data":{"issueConnectionToken":{"token":"a.b.c"}}}`)
				return
			}
			_, _ = io.WriteString(w, `{"data":{"workspaceLookup":{"id":"6f9619ff-8b86-4d11-b42d-00c04fc964ff","name":"field notes"}}}`)
		}))
		c, err := NewAuthenticated(srv.URL+"/graphql", Auth{Credential: "master", Host: "127.0.0.1:8000", Workspace: workspace})
		if err != nil {
			t.Fatal(err)
		}
		ws, err := c.LookupWorkspace("field notes")
		srv.Close()
		if err != nil || ws.ID != "6f9619ff-8b86-4d11-b42d-00c04fc964ff" {
			t.Fatalf("workspace %q: %+v %v", workspace, ws, err)
		}
		if len(targets) != 1 || targets[0] != "/h/master/mcp?client=flmnt-cli" {
			t.Fatalf("workspace %q: token targets %q", workspace, targets)
		}
	}
}
