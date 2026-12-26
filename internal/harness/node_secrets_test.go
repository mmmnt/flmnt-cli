package harness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/99designs/keyring"
)

// fromTheIdentity are the release's environment secrets a local command hands from the machine's local identity, not
// from the node's minted secrets (cmd/local_harness.go): the identity itself and the host credential's hash.
var fromTheIdentity = map[string]bool{"flmnt-local-identity": true, "flmnt-host-credential": true}

// Every secret the pinned release reads from the compose process's environment (testdata/release.json, rendered by
// Compose from the release's compose.yaml) is one EnsureNodeSecrets mints and Env hands, under the variable the
// release names, unless the local identity supplies it: a secret the CLI does not mint is an unset variable, and its
// store comes up on an empty credential (FLMNT-ADR-013 N2 as amended, SL-1; N3 as amended 2026-12-16, FLMNT-SEC-03 (b)).
func TestEveryEnvironmentSecretOfThePinnedReleaseIsMinted(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "release.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Secrets map[string]struct {
			Environment string `json:"environment"`
		} `json:"secrets"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	secrets, err := EnsureNodeSecrets(keyring.NewArrayKeyring(nil))
	if err != nil {
		t.Fatal(err)
	}
	handed := map[string]string{}
	for _, entry := range secrets.Env() {
		name, value, _ := strings.Cut(entry, "=")
		handed[name] = value
	}
	read := 0
	for name, secret := range doc.Secrets {
		if secret.Environment == "" || fromTheIdentity[name] {
			continue
		}
		read++
		if handed[secret.Environment] == "" {
			t.Errorf("the release reads %s from %s, which the CLI does not mint", name, secret.Environment)
		}
	}
	if read == 0 {
		t.Fatal("the release reads no secret from the environment: the sweep judged nothing")
	}
}

// Core's and engine's own users at the event store and the cache each have a password of their own, kept in the ring
// and handed again on every later start.
func TestThePerServiceStoreUsersAreDistinctAndKept(t *testing.T) {
	ring := keyring.NewArrayKeyring(nil)
	first, err := EnsureNodeSecrets(ring)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for _, name := range StoreUsers {
		value := first.Values[name]
		if len(value) != 64 {
			t.Fatalf("%s: %d characters, want 64 hex", name, len(value))
		}
		if other, dup := seen[value]; dup {
			t.Fatalf("%s and %s share a password", name, other)
		}
		seen[value] = name
	}
	again, err := EnsureNodeSecrets(ring)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range StoreUsers {
		if again.Values[name] != first.Values[name] {
			t.Fatalf("%s was minted again", name)
		}
	}
}
