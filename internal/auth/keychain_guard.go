package auth

import (
	"errors"
	"testing"

	"github.com/99designs/keyring"
)

// ErrRealKeychainUnderTest: a default opener reached for a real OS keychain inside a `go test` binary.
var ErrRealKeychainUnderTest = errors.New("refused under go test: the real OS keychain is never opened by a test; stub the ring's seam")

// underTest reports a binary built by `go test`; a release build is never one.
var underTest = testing.Testing()

// realSecurityBin is the macOS `security` CLI itself; a test that stubs securityBin runs its stub.
const realSecurityBin = "/usr/bin/security"

// openBackends is keyring.Open for every default ring opener. Under `go test` it keeps the file backend alone, which
// lands in the test's temporary HOME, and refuses a ring with no file backend: no test, stubbed or not, reaches a real
// OS keychain.
func openBackends(cfg keyring.Config) (keyring.Keyring, error) {
	if underTest {
		var files []keyring.BackendType
		for _, b := range cfg.AllowedBackends {
			if b == keyring.FileBackend {
				files = append(files, b)
			}
		}
		if len(files) == 0 {
			return nil, ErrRealKeychainUnderTest
		}
		cfg.AllowedBackends = files
	}
	return keyring.Open(cfg)
}
