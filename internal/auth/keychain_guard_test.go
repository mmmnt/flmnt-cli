package auth

import (
	"errors"
	"testing"

	"github.com/99designs/keyring"
)

/*
Under `go test` the default openers never reach a real OS keychain, whatever a test forgot to stub (v2.4.1: a
test once reached the real HOME because its package's isolation was set up by hand). keyring.Open is given the file
backend alone, in the test's temporary HOME, and a ring with no file backend is refused; the macOS `security` binary
itself is refused; a test that stubs the binary (forceKeychain) or a seam runs as before.
*/
func TestUnderGoTestTheOSKeychainsAreRefused(t *testing.T) {
	osOnly := keyring.Config{ServiceName: "flmnt-guard-test", AllowedBackends: []keyring.BackendType{keyring.KeychainBackend, keyring.SecretServiceBackend, keyring.WinCredBackend}}
	if _, err := openBackends(osOnly); !errors.Is(err, ErrRealKeychainUnderTest) {
		t.Fatalf("an OS-keychain-only ring opened under go test: %v", err)
	}
	for name, open := range map[string]func() (keyring.Keyring, error){"the identity ring": OpenIdentityRing, "the legacy token ring": openLegacyTokenRingDefault} {
		if err := openAndRead(open); !errors.Is(err, ErrRealKeychainUnderTest) {
			t.Fatalf("%s's default opener reached a keychain under go test: %v", name, err)
		}
	}
	if _, _, err := runSecurityInput(nil, "show-keychain-info"); !errors.Is(err, ErrRealKeychainUnderTest) {
		t.Fatalf("the real security binary ran under go test: %v", err)
	}
}

func TestUnderGoTestTheTokenRingFallsToAFileInTheTemporaryHome(t *testing.T) {
	ring, err := openBackends(keychainConfig())
	if err != nil {
		t.Fatal(err)
	}
	if err := ring.Set(keyring.Item{Key: "k", Data: []byte("v")}); err != nil {
		t.Fatal(err)
	}
	_ = ring.Remove("k")
}

// openAndRead opens a ring and reads from it: on macOS the ring opens without running anything and its first read is
// where `security` would run.
func openAndRead(open func() (keyring.Keyring, error)) error {
	ring, err := open()
	if err != nil {
		return err
	}
	_, err = ring.Get("flmnt-guard-test")
	return err
}
