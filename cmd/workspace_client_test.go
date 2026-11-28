package cmd

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mmmnt/flmnt-cli/v2/internal/auth"
)

/*
`flmnt workspace list` on a loopback server sends no Authorization header (CD-10), even with a token

	left in the keychain, and is not refused for lacking one.
*/
func TestWorkspaceClientSendsNoHeaderToALoopbackServer(t *testing.T) {
	var seen string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"data":{"me":{"workspaces":[]}}}`))
	}))
	defer srv.Close()
	t.Setenv("FILAMENT_GRAPHQL_ENDPOINT", srv.URL)
	stubKeychain(t, freshJWT(t, "a-token-left-from-before"), nil)
	if err := workspaceListCmd.Flags().Set("server-url", "http://localhost:8000/mcp"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = workspaceListCmd.Flags().Set("server-url", "") })

	client, err := workspaceClient(workspaceListCmd)
	if err != nil {
		t.Fatalf("workspaceClient: %v", err)
	}
	if _, err := myWorkspaces(client); err != nil {
		t.Fatal(err)
	}
	if seen != "" {
		t.Fatalf("the router saw %q, want no Authorization header", seen)
	}
}

/*
A hosted server with no stored token is refused with the login that fills the keychain for it; a

	loopback server needs none.
*/
func TestWorkspaceClientRefusalNamesTheLoginForTheServer(t *testing.T) {
	t.Setenv("FILAMENT_GRAPHQL_ENDPOINT", "http://127.0.0.1:1/graphql")
	stubKeychain(t, "", auth.ErrNotFound)
	t.Cleanup(func() { _ = workspaceListCmd.Flags().Set("server-url", "") })

	cases := map[string]string{
		"https://mcp.production.flmnt.ai/mcp": "not logged in to https://mcp.production.flmnt.ai/mcp: run `flmnt login --server-url https://mcp.production.flmnt.ai/mcp`",
	}
	for server, want := range cases {
		if err := workspaceListCmd.Flags().Set("server-url", server); err != nil {
			t.Fatal(err)
		}
		_, err := workspaceClient(workspaceListCmd)
		if err == nil || err.Error() != want {
			t.Errorf("%s: got %v, want %q", server, err, want)
		}
	}
}
