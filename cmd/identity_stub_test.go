package cmd

import (
	"testing"

	"github.com/99designs/keyring"
	"github.com/mmmnt/flmnt-cli/v2/internal/identity"
)

const testLocalSub = "local_34f68591-fdb4-5336-aa6a-d772cca9bd8a"

// stubIdentityRing gives a test an in-memory identity keyring and a fresh HOME, so identity.Save and
// identity.Load never reach the real keychain.
func stubIdentityRing(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	ring := keyring.NewArrayKeyring(nil)
	orig := identity.OpenRing
	identity.OpenRing = func() (keyring.Keyring, error) { return ring, nil }
	ringStubbed = true
	t.Cleanup(func() { identity.OpenRing = orig; ringStubbed = false })
}

// stubLocalIdentity makes the local login the given identity (or its absence).
func stubLocalIdentity(t *testing.T, id identity.Identity, err error) {
	t.Helper()
	orig := identityLoad
	identityLoad = func() (identity.Identity, error) { return id, err }
	t.Cleanup(func() { identityLoad = orig })
}
