package harness

import (
	"strings"
	"testing"

	"github.com/99designs/keyring"
)

// isolated keeps a test away from the person's keychain and home: an in-memory ring under a throwaway HOME.
func isolated(t *testing.T) keyring.Keyring {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	return keyring.NewArrayKeyring(nil)
}

// FLMNT-ADR-013 N3 as amended 2026-12-16 (founder, SQ-1, flmnt decision 7a7c24b4): core and engine each hold their own
// user at the event store and at the cache, so a start hands compose four per-service passwords beside the stores' own.
func TestEnsureNodeSecretsMintsCoresAndEnginesOwnUsersAtTheEventStoreAndTheCache(t *testing.T) {
	secrets, err := EnsureNodeSecrets(isolated(t))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for _, name := range []string{"flmnt-eventstore", "flmnt-redis"} {
		seen[secrets.Values[name]] = name
	}
	for _, name := range ServiceUserSecrets {
		value := secrets.Values[name]
		if len(value) != 64 {
			t.Fatalf("%s: want a 32-byte hex password, got %q", name, value)
		}
		if other, dup := seen[value]; dup {
			t.Fatalf("%s shares its value with %s", name, other)
		}
		seen[value] = name
	}
	env := strings.Join(secrets.Env(), "\n")
	for _, variable := range []string{
		"FLMNT_SECRET_EVENTSTORE_CORE=",
		"FLMNT_SECRET_EVENTSTORE_ENGINE=",
		"FLMNT_SECRET_REDIS_CORE=",
		"FLMNT_SECRET_REDIS_ENGINE=",
	} {
		if !strings.Contains(env, variable) {
			t.Fatalf("the compose environment lacks %s", variable)
		}
	}
}

func TestEnsureNodeSecretsKeepsThePerServicePasswordsItMinted(t *testing.T) {
	ring := isolated(t)
	first, err := EnsureNodeSecrets(ring)
	if err != nil {
		t.Fatal(err)
	}
	second, err := EnsureNodeSecrets(ring)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range ServiceUserSecrets {
		if first.Values[name] != second.Values[name] {
			t.Fatalf("%s changed between starts", name)
		}
	}
}
