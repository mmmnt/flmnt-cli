package cmd

import (
	"errors"
	"strings"
	"testing"

	"github.com/mmmnt/flmnt-cli/v2/internal/apiclient"
	"github.com/spf13/cobra"
)

func setupCommandFor(t *testing.T, serverURL string) *cobra.Command {
	t.Helper()
	c := &cobra.Command{}
	c.Flags().String("server-url", serverURL, "")
	return c
}

func TestHostSetupResolvesTheProjectThroughTheDoorsLookupWithNoHeader(t *testing.T) {
	endpoint, got := fakeRouter(t, lookupLabBook)
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())
	t.Setenv("FLMNT_GRAPHQL_ENDPOINT", endpoint)
	id, name, err := resolveSetupProject(setupCommandFor(t, "http://127.0.0.1:8000/mcp"), "lab book")
	if err != nil || id != "6f9619ff-8b86-4d11-b42d-00c04fc964ff" || name != "lab book" {
		t.Fatalf("%q %q %v", id, name, err)
	}
	if len(*got) != 1 || !strings.Contains((*got)[0].Query, "workspaceLookup") || (*got)[0].Auth != "" {
		t.Fatalf("sent: %+v", *got)
	}
}

func TestHostSetupPassesTheLookupsRefusalThrough(t *testing.T) {
	endpoint, _ := fakeRouter(t, notFound)
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())
	t.Setenv("FLMNT_GRAPHQL_ENDPOINT", endpoint)
	if _, _, err := resolveSetupProject(setupCommandFor(t, "http://127.0.0.1:8000/mcp"), "lab book"); err == nil || !strings.Contains(err.Error(), "WORKSPACE_NOT_FOUND") {
		t.Fatalf("expected the refusal, got %v", err)
	}
}

func TestHostSetupWithNoFlmntRunningKeepsTheValueAsGiven(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())
	t.Setenv("FLMNT_GRAPHQL_ENDPOINT", "http://127.0.0.1:1/graphql")
	id, name, err := resolveSetupProject(setupCommandFor(t, "http://127.0.0.1:8000/mcp"), "6f9619ff-8b86-4d11-b42d-00c04fc964ff")
	if err != nil || id != "6f9619ff-8b86-4d11-b42d-00c04fc964ff" || name != id {
		t.Fatalf("%q %q %v", id, name, err)
	}
}

/*
The local node this machine runs may be the TypeScript edition, whose router has no workspaceLookup: it answers
a GraphQL validation error, not a refusal. Setup then resolves the project the way `flmnt workspace list` reads
it, through the workspace query that edition serves, and writes the workspace's id, never the name as given.
*/
func TestHostSetupOnANodeWithoutTheLookupResolvesThroughTheWorkspaceQuery(t *testing.T) {
	endpoint, got := fakeRouter(t,
		`{"errors":[{"message":"Cannot query field \"workspaceLookup\" on type \"Query\"."}]}`,
		`{"data":{"me":{"workspaces":[{"id":"41e9e468-6156-4e11-80a3-bfe38ece3feb","name":"health","isOwner":true,"ownerUsername":"u"}]}}}`)
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())
	t.Setenv("FLMNT_GRAPHQL_ENDPOINT", endpoint)
	orig := newWorkspaceClient
	newWorkspaceClient = func(*cobra.Command) (*apiclient.Client, error) { return apiclient.New(endpoint, "tok"), nil }
	t.Cleanup(func() { newWorkspaceClient = orig })

	id, name, err := resolveSetupProject(setupCommandFor(t, "http://127.0.0.1:8000/mcp"), "health")
	if err != nil || id != "41e9e468-6156-4e11-80a3-bfe38ece3feb" || name != "health" {
		t.Fatalf("%q %q %v", id, name, err)
	}
	if len(*got) != 2 || !strings.Contains((*got)[1].Query, "me { workspaces") {
		t.Fatalf("sent: %+v", *got)
	}
}

func TestHostSetupOnANodeWithoutTheLookupPassesTheWorkspaceClientsErrorThrough(t *testing.T) {
	endpoint, _ := fakeRouter(t, `{"errors":[{"message":"Cannot query field \"workspaceLookup\" on type \"Query\"."}]}`)
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())
	t.Setenv("FLMNT_GRAPHQL_ENDPOINT", endpoint)
	orig := newWorkspaceClient
	newWorkspaceClient = func(*cobra.Command) (*apiclient.Client, error) { return nil, errors.New("not signed in") }
	t.Cleanup(func() { newWorkspaceClient = orig })

	if _, _, err := resolveSetupProject(setupCommandFor(t, "http://127.0.0.1:8000/mcp"), "health"); err == nil || err.Error() != "not signed in" {
		t.Fatalf("expected the client's error, got %v", err)
	}
}
