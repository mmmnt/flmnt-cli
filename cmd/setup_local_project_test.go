package cmd

import (
	"strings"
	"testing"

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
