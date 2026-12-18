package auth

import (
	"errors"
	"os"
	"testing"

	"github.com/99designs/keyring"
	"github.com/mmmnt/flmnt-cli/v2/internal/testhome"
)

// TestMain keeps this package's tests off the machine's real state: HOME is a temporary directory (testhome), so no
// marker or file lands under the real ~/.flmnt, and the legacy token service is out of reach unless a test stubs it.
// The default OS-keychain openers refuse under go test on their own (ErrRealKeychainUnderTest).
func TestMain(m *testing.M) {
	openLegacyTokenRing = func() (keyring.Keyring, error) {
		return nil, errors.New("test: the real keychain's legacy token service is out of reach")
	}
	os.Exit(testhome.Run(m))
}
