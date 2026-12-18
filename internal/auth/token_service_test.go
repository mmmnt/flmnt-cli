package auth

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/99designs/keyring"
)

// tokenRings stubs the token ring and the legacy service's ring with in-memory ones, in a temporary HOME, and captures
// the notices; it answers the two rings, the notices and how many times the legacy ring was opened.
func tokenRings(t *testing.T, legacyItems ...keyring.Item) (current, legacy keyring.Keyring, notices *bytes.Buffer, opens *int) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	current, legacy = keyring.NewArrayKeyring(nil), keyring.NewArrayKeyring(legacyItems)
	n := 0
	notices = &bytes.Buffer{}
	origBackend, origLegacy, origNotices := openTokenBackend, openLegacyTokenRing, tokenNotices
	openTokenBackend = func() (keyring.Keyring, error) { return current, nil }
	openLegacyTokenRing = func() (keyring.Keyring, error) { n++; return legacy, nil }
	tokenNotices = notices
	t.Cleanup(func() { openTokenBackend, openLegacyTokenRing, tokenNotices = origBackend, origLegacy, origNotices })
	return current, legacy, notices, &n
}

// v2.4.1: the tokens' keychain service was "quorum-cli", an older product's name. It is flmnt-tokens, beside
// flmnt-identity, and what a machine kept under the old service is moved on the first open.
func TestTheTokenServiceIsNamedForFlmnt(t *testing.T) {
	if keychainService != "flmnt-tokens" || keychainConfig().ServiceName != "flmnt-tokens" || newSecurityKeyring().service != "flmnt-tokens" {
		t.Fatalf("the token service is %q", keychainService)
	}
}

func TestOpeningTheTokenRingMovesTheOldServicesItemsAndNeverOverwrites(t *testing.T) {
	current, legacy, notices, _ := tokenRings(t,
		keyring.Item{Key: "https://a|access_token", Data: []byte("only-old")},
		keyring.Item{Key: "https://b|access_token", Data: []byte("same")},
		keyring.Item{Key: "https://c|access_token", Data: []byte("old-secret-value")},
	)
	_ = current.Set(keyring.Item{Key: "https://b|access_token", Data: []byte("same")})
	_ = current.Set(keyring.Item{Key: "https://c|access_token", Data: []byte("new-value")})
	if _, err := openTokenRing(); err != nil {
		t.Fatal(err)
	}
	if got, err := current.Get("https://a|access_token"); err != nil || string(got.Data) != "only-old" {
		t.Fatalf("the old service's item was not moved: %v", err)
	}
	if got, _ := current.Get("https://c|access_token"); string(got.Data) != "new-value" {
		t.Fatal("an item the new service holds was overwritten")
	}
	for _, key := range []string{"https://a|access_token", "https://b|access_token"} {
		if _, err := legacy.Get(key); !errors.Is(err, keyring.ErrKeyNotFound) {
			t.Fatalf("%s stayed under the old service", key)
		}
	}
	if _, err := legacy.Get("https://c|access_token"); err != nil {
		t.Fatal("a differing copy under the old service was removed")
	}
	said := notices.String()
	if !strings.Contains(said, "quorum-cli") || !strings.Contains(said, "https://c|access_token") || strings.Count(said, "\n") != 1 {
		t.Fatalf("the differing copy is not named once by service and key: %q", said)
	}
	if strings.Contains(said, "old-secret-value") || strings.Contains(said, "new-value") {
		t.Fatal("a notice printed a value")
	}
}

// The move runs once per machine: once it has run, the old service is not read again.
func TestTheOldServiceIsReadOnlyOnce(t *testing.T) {
	_, _, notices, opens := tokenRings(t, keyring.Item{Key: "k", Data: []byte("v")})
	for range 2 {
		if _, err := openTokenRing(); err != nil {
			t.Fatal(err)
		}
	}
	if *opens != 1 {
		t.Fatalf("the old service was opened %d times", *opens)
	}
	if notices.Len() != 0 {
		t.Fatalf("notices: %q", notices.String())
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("HOME"), ".flmnt")); err != nil {
		t.Fatal(err)
	}
}

// A machine with no old service to read (no OS keychain, or nothing there) opens its ring as before.
func TestNoOldServiceIsNotAnError(t *testing.T) {
	tokenRings(t)
	openLegacyTokenRing = func() (keyring.Keyring, error) { return nil, errors.New("no keychain") }
	if _, err := openTokenRing(); err != nil {
		t.Fatal(err)
	}
}

// A logout leaves no token under either service: what the move left under the old one, a differing copy included,
// is removed with the rest.
func TestDeleteAllTokensClearsTheOldServiceToo(t *testing.T) {
	current, legacy, _, _ := tokenRings(t,
		keyring.Item{Key: "https://c|access_token", Data: []byte("old")},
		keyring.Item{Key: "https://d|refresh_token", Data: []byte("old-d")},
	)
	_ = current.Set(keyring.Item{Key: "https://c|access_token", Data: []byte("new")})
	if _, err := openTokenRing(); err != nil {
		t.Fatal(err)
	}
	removed, err := DeleteAllTokens()
	if err != nil {
		t.Fatal(err)
	}
	for name, ring := range map[string]keyring.Keyring{"the token service": current, "the old service": legacy} {
		if keys, _ := ring.Keys(); len(keys) != 0 {
			t.Fatalf("%s still holds %v", name, keys)
		}
	}
	if got := OriginsOf(removed); len(got) != 2 {
		t.Fatalf("removed origins: %v", got)
	}
}
