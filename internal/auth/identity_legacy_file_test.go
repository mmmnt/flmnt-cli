package auth

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/99designs/keyring"
)

// seedLegacyIdentityFile writes items into ~/.flmnt/identity the way an older build did: the file backend under the
// identity service's constant password.
func seedLegacyIdentityFile(t *testing.T, items map[string]string) string {
	t.Helper()
	cfg := identityKeychainConfig()
	ring, err := keyring.Open(keyring.Config{ServiceName: cfg.ServiceName, AllowedBackends: []keyring.BackendType{keyring.FileBackend}, FileDir: cfg.FileDir, FilePasswordFunc: cfg.FilePasswordFunc})
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range items {
		if err := ring.Set(keyring.Item{Key: k, Data: []byte(v)}); err != nil {
			t.Fatal(err)
		}
	}
	return cfg.FileDir
}

func stubIdentityBackend(t *testing.T, ring keyring.Keyring) {
	t.Helper()
	orig := openIdentityBackend
	t.Cleanup(func() { openIdentityBackend = orig })
	openIdentityBackend = func(keyring.Config) (keyring.Keyring, error) { return ring, nil }
}

/*
An identity an older build kept in ~/.flmnt/identity is moved into the OS keychain the first time it answers, and the

	file goes, so a Linux machine keeps its sub, its host credential and its node's secrets.
*/
func TestTheIdentityFileAnOlderBuildWroteIsMovedIntoTheOSKeychain(t *testing.T) {
	forceLinux(t)
	t.Setenv("HOME", t.TempDir())
	dir := seedLegacyIdentityFile(t, map[string]string{"identity": `{"sub":"local_x"}`, "host-credential": "master"})
	osRing := keyring.NewArrayKeyring(nil)
	stubIdentityBackend(t, osRing)

	if _, err := OpenIdentityRing(); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{"identity": `{"sub":"local_x"}`, "host-credential": "master"} {
		if item, err := osRing.Get(k); err != nil || string(item.Data) != want {
			t.Fatalf("%s: %q %v", k, item.Data, err)
		}
	}
	assertGone(t, dir)
}

/* An item the OS keychain already holds is never overwritten; the file's copy is left where it is. */
func TestTheIdentityFileNeverOverwritesWhatTheOSKeychainHolds(t *testing.T) {
	forceLinux(t)
	t.Setenv("HOME", t.TempDir())
	dir := seedLegacyIdentityFile(t, map[string]string{"identity": `{"sub":"local_old"}`})
	ring := keyring.NewArrayKeyring([]keyring.Item{{Key: "identity", Data: []byte(`{"sub":"local_new"}`)}})
	stubIdentityBackend(t, ring)

	if _, err := OpenIdentityRing(); err != nil {
		t.Fatal(err)
	}
	if item, _ := ring.Get("identity"); string(item.Data) != `{"sub":"local_new"}` {
		t.Fatalf("overwritten: %q", item.Data)
	}
	if entries, err := readDir(dir); err != nil || len(entries) == 0 {
		t.Fatalf("the file's copy is gone: %v %v", entries, err)
	}
}

func readDir(dir string) ([]os.DirEntry, error) { return os.ReadDir(dir) }

func assertGone(t *testing.T, dir string) {
	t.Helper()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("%s is still there: %v", filepath.Clean(dir), err)
	}
}
