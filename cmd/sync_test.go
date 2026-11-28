package cmd

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mmmnt/flmnt-cli/v2/internal/auth"
	"github.com/mmmnt/flmnt-cli/v2/internal/identity"
	"github.com/mmmnt/flmnt-cli/v2/internal/sync"
)

func TestSyncCommandsAreRegisteredWithExpectedFlags(t *testing.T) {
	sub := map[string]bool{}
	for _, c := range syncCmd.Commands() {
		sub[c.Name()] = true
		if c.Flags().Lookup("dry-run") == nil {
			t.Fatalf("%s missing --dry-run flag", c.Name())
		}
		if c.Flags().Lookup("local-auth-cmd") != nil {
			t.Fatalf("%s still carries --local-auth-cmd; the helper it named is retired", c.Name())
		}
	}
	if !sub["push"] || !sub["pull"] {
		t.Fatalf("expected push and pull subcommands, got %v", sub)
	}
}

func TestResolveRemoteServerURLFallsBackToLoginConfig(t *testing.T) {
	t.Setenv("FLMNT_SERVER_URL", "")
	t.Setenv("QUORUM_SERVER_URL", "")
	orig := authHeaderLoadConfig
	authHeaderLoadConfig = func() (auth.CLIConfig, error) {
		return auth.CLIConfig{ServerURL: "https://mcp.staging.flmnt.dev"}, nil
	}
	t.Cleanup(func() { authHeaderLoadConfig = orig })

	if got := resolveRemoteServerURL(syncPushCmd); got != "https://mcp.staging.flmnt.dev" {
		t.Fatalf("resolveRemoteServerURL = %q, want the login-config ServerURL", got)
	}
}

func TestResolveRemoteServerURLPrefersRemoteURLFlag(t *testing.T) {
	if err := syncPushCmd.Flags().Set("remote-url", "https://override.example"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syncPushCmd.Flags().Set("remote-url", "") })

	if got := resolveRemoteServerURL(syncPushCmd); got != "https://override.example" {
		t.Fatalf("resolveRemoteServerURL = %q, want the --remote-url override", got)
	}
}

/*
sync's local side is this machine's flmnt, which acts as its own local identity: it is sent no

	Authorization header (CD-10), and there is no local token to read or mint (CL-2), so neither an
	empty keychain nor a missing identity stops it.
*/
func TestResolveLocalEndpointSendsNoAuthorizationHeader(t *testing.T) {
	stubKeychain(t, freshJWT(t, "a-token-left-from-before"), nil)
	stubLocalIdentity(t, identity.Identity{}, identity.ErrNotFound)
	var seenAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"data":{}}`))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("FILAMENT_GRAPHQL_ENDPOINT", srv.URL)

	ep, err := resolveLocalEndpoint(syncPushCmd)
	if err != nil {
		t.Fatalf("resolveLocalEndpoint: %v", err)
	}
	if ep.Ref != defaultLocalURL || ep.Workspace != defaultLocalWorkspace {
		t.Fatalf("defaults wrong: %s / %s", ep.Ref, ep.Workspace)
	}
	if err := ep.GQL.Query("query { __typename }", nil, nil); err != nil {
		t.Fatal(err)
	}
	if seenAuth != "" {
		t.Fatalf("Authorization sent to the local side: %q", seenAuth)
	}
}

/* --take decides every collision alike; the interactive resolver asks l or c per record and stops on anything else. */
func TestCollisionResolverTakesAllOrAsksPerRecord(t *testing.T) {
	cs := []sync.Collision{
		{StreamSuffix: "domain", CorrelationID: "d1", Existing: `{"payload":{"content":"local"},"actor":{"sub":"local_a","clientId":"c"}}`, Incoming: `{"payload":{"content":"cloud"},"actor":{"sub":"u-1","clientId":"c"}}`},
		{StreamSuffix: "domain", CorrelationID: "d2", Existing: `{"payload":{"content":"x"}}`, Incoming: `{"payload":{"content":"y"}}`},
	}
	all, err := collisionResolver(syncPullCmd, "local")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := all(cs)
	if len(got) != 2 || got[0].Take != "EXISTING" || got[1].Take != "EXISTING" {
		t.Fatalf("--take local keeps every record: %v", got)
	}
	cloud, _ := collisionResolver(syncPullCmd, "cloud")
	got, _ = cloud(cs)
	if got[0].Take != "INCOMING" {
		t.Fatalf("--take cloud takes every record: %v", got)
	}
	if _, err := collisionResolver(syncPullCmd, "sideways"); err == nil {
		t.Fatal("an unknown --take is refused")
	}

	var out bytes.Buffer
	syncPullCmd.SetOut(&out)
	syncPullCmd.SetIn(strings.NewReader("c\nl\n"))
	t.Cleanup(func() { syncPullCmd.SetOut(nil); syncPullCmd.SetIn(nil) })
	ask, _ := collisionResolver(syncPullCmd, "")
	got, err = ask(cs)
	if err != nil || len(got) != 2 || got[0].Take != "INCOMING" || got[1].Take != "EXISTING" {
		t.Fatalf("answers c then l: %v %v", got, err)
	}
	for _, want := range []string{"[1/2] domain / d1", "payload", "local: {\"content\":\"local\"}", "cloud: {\"content\":\"cloud\"}", "actor", "[l/c]"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("the diff names what differs; want %q in %q", want, out.String())
		}
	}

	syncPullCmd.SetIn(strings.NewReader(""))
	ask, _ = collisionResolver(syncPullCmd, "")
	if _, err := ask(cs); err == nil || !strings.Contains(err.Error(), "--take") {
		t.Fatalf("no answer stops the pull and names --take: %v", err)
	}
}
