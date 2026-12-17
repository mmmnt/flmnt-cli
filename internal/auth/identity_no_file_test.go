package auth

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/99designs/keyring"
)

func forceLinux(t *testing.T) {
	t.Helper()
	orig := goosForKeychain
	goosForKeychain = "linux"
	t.Cleanup(func() { goosForKeychain = orig })
}

/*
Rank 215, option (b) (the founder, 2026-12-17): the identity ring — the identity, the host credential and the local

	node's secrets — is kept only in an OS keychain. Its backends never include the file backend.
*/
func TestTheIdentityRingNeverAllowsTheFileBackend(t *testing.T) {
	for _, b := range identityKeychainConfig().AllowedBackends {
		if b == keyring.FileBackend {
			t.Fatalf("the identity ring allows the file backend: %v", identityKeychainConfig().AllowedBackends)
		}
	}
}

/*
With no OS keychain answering (Linux with no Secret Service), opening the identity ring is refused with how to start

	one, and nothing is written under ~/.flmnt.
*/
func TestOpeningTheIdentityRingWithNoSecretServiceIsRefusedWithTheRemedy(t *testing.T) {
	forceLinux(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	orig := openIdentityBackend
	t.Cleanup(func() { openIdentityBackend = orig })
	var asked keyring.Config
	openIdentityBackend = func(cfg keyring.Config) (keyring.Keyring, error) {
		asked = cfg
		return nil, keyring.ErrNoAvailImpl
	}

	_, err := OpenIdentityRing()
	if err == nil {
		t.Fatal("want a refusal")
	}
	if !errors.Is(err, ErrNoSecretService) {
		t.Fatalf("err = %v, want ErrNoSecretService", err)
	}
	for _, want := range []string{"Secret Service", "gnome-keyring-daemon", "KeePassXC"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not name %q: %v", want, err)
		}
	}
	for _, b := range asked.AllowedBackends {
		if b == keyring.FileBackend {
			t.Fatal("the file backend was offered")
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".flmnt", "identity")); !os.IsNotExist(err) {
		t.Fatalf("~/.flmnt/identity was written: %v", err)
	}
}

/* Where the identity is kept is never described as a file, let alone an encrypted one. */
func TestTheIdentityStorageIsNeverDescribedAsAFile(t *testing.T) {
	forceLinux(t)
	if got := IdentityStorageDescription(); strings.Contains(got, "file") || strings.Contains(got, "encrypted") {
		t.Fatalf("IdentityStorageDescription = %q", got)
	}
}

/*
The hosted logins' token ring may stay a 0600 file, described honestly: readable only by this user, and protected by

	the file mode alone, since its encryption password is in flmnt's source.
*/
func TestTheTokenFileIsDescribedHonestly(t *testing.T) {
	got := describeStorage(keyring.FileBackend, "/home/u/.flmnt/keyring")
	if strings.Contains(got, "encrypted") {
		t.Fatalf("describeStorage = %q", got)
	}
	for _, want := range []string{"/home/u/.flmnt/keyring", "0600", "file mode"} {
		if !strings.Contains(got, want) {
			t.Errorf("describeStorage = %q, want it to name %q", got, want)
		}
	}
}
