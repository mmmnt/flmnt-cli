package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// envStub is a docker that writes each FLMNT_SECRET_ variable it was given to a file of that name under
// $FAKE_ENV_DUMP, for every call, and prints its arguments.
const envStub = `#!/bin/sh
for v in $(env | sed -n 's/^\(FLMNT_SECRET_[A-Z0-9_]*\)=.*/\1/p'); do printenv "$v" > "$FAKE_ENV_DUMP/$v"; done
echo "$FLMNT_VOLUMES|$*"
`

// composeEnv makes the stub docker record the secrets each compose call is handed, and returns where they land.
func composeEnv(t *testing.T) string {
	t.Helper()
	stub := dockerStub
	dockerStub = envStub
	t.Cleanup(func() { dockerStub = stub })
	dump := t.TempDir()
	t.Setenv("FAKE_ENV_DUMP", dump)
	return dump
}

func handed(t *testing.T, dump string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dump)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, e := range entries {
		raw, err := os.ReadFile(filepath.Join(dump, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		got[e.Name()] = strings.TrimSuffix(string(raw), "\n")
	}
	return got
}

func TestLocalUpHandsComposeEachStoresPasswordFromTheKeychainMintedOnce(t *testing.T) {
	stubIdentityRing(t)
	cfg := `{"compose_files":["compose.yaml"],"volumes_path":"` + t.TempDir() + `"}`
	dump := composeEnv(t)
	if _, _, err := runLocalHarness(t, cfg, "up"); err != nil {
		t.Fatal(err)
	}
	first := handed(t, dump)
	for _, v := range []string{"FLMNT_SECRET_EVENTSTORE", "FLMNT_SECRET_NEO4J", "FLMNT_SECRET_REDIS"} {
		if len(first[v]) < 32 {
			t.Fatalf("compose was handed %s=%q, want a minted password", v, first[v])
		}
	}
	dump = composeEnv(t)
	if _, _, err := runLocalHarness(t, cfg, "up"); err != nil {
		t.Fatal(err)
	}
	again := handed(t, dump)
	for _, v := range []string{"FLMNT_SECRET_EVENTSTORE", "FLMNT_SECRET_NEO4J", "FLMNT_SECRET_REDIS"} {
		if again[v] != first[v] {
			t.Fatalf("%s changed between two starts: the keychain's value was not kept", v)
		}
	}
}

func TestTheGraphStoresSecretNamesItsUserBeforeThePassword(t *testing.T) {
	dump := composeEnv(t)
	if _, _, err := runLocalHarness(t, `{"compose_files":["compose.yaml"],"volumes_path":"`+t.TempDir()+`"}`, "up"); err != nil {
		t.Fatal(err)
	}
	got := handed(t, dump)["FLMNT_SECRET_NEO4J"]
	if !strings.HasPrefix(got, "neo4j/") || len(got) < len("neo4j/")+32 {
		t.Fatalf("FLMNT_SECRET_NEO4J=%q, want neo4j/<password>, as the image reads NEO4J_AUTH", got)
	}
}
