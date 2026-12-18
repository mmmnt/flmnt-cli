package auth

import (
	"errors"
	"os"
	"testing"

	"github.com/99designs/keyring"
)

// TestMain keeps this package's tests off the machine's real state: HOME is a temporary directory, so no marker or
// file lands under the real ~/.flmnt, and the legacy token service is out of reach unless a test stubs it, so opening
// the token ring never reads the real keychain's old items.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "flmnt-auth-test-home-")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("HOME", home)
	openLegacyTokenRing = func() (keyring.Keyring, error) {
		return nil, errors.New("test: the real keychain's legacy token service is out of reach")
	}
	code := m.Run()
	_ = os.RemoveAll(home)
	os.Exit(code)
}
