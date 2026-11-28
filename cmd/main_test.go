package cmd

import (
	"os"
	"testing"

	"github.com/mmmnt/flmnt-cli/v2/internal/auth"
)

// TestMain keeps every test off the real token store: a loopback server is sent the keychain token
// again (flmnt 78e9695d), so a command a test runs against one would otherwise read this machine's
// keychain. A test that needs a token stubs authHeaderLoadToken itself.
func TestMain(m *testing.M) {
	authHeaderLoadToken = func(string) (auth.TokenSet, error) { return auth.TokenSet{}, auth.ErrNotFound }
	os.Exit(m.Run())
}
