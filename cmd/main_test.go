package cmd

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/99designs/keyring"
	"github.com/mmmnt/flmnt-cli/v2/internal/auth"
	"github.com/mmmnt/flmnt-cli/v2/internal/harness"
	"github.com/mmmnt/flmnt-cli/v2/internal/identity"
	"github.com/mmmnt/flmnt-cli/v2/internal/localadmin"
	"github.com/mmmnt/flmnt-cli/v2/internal/testhome"
)

// errRealStore is what every seam onto a real store or the real broker answers in this package's
// tests unless the test stubs it.
var errRealStore = errors.New("test: the real token store, identity ring and broker are out of reach")

// TestMain keeps every test off this machine's real state. A loopback server is sent the keychain
// token again (flmnt 78e9695d), and sync's local side mints one from the identity when the keychain
// holds none, so an unstubbed test would otherwise read the real keychain and identity, run a real
// device grant against a running harness, and store its token. HOME is a temporary directory (testhome), the
// identity ring and the token ring are in memory, and the token store, discovery, the device grant and the harness's
// admin listener refuse; a test that needs any of them stubs it itself.
func TestMain(m *testing.M) {
	ring := keyring.NewArrayKeyring(nil)
	identity.OpenRing = func() (keyring.Keyring, error) { return ring, nil }
	tokens := keyring.NewArrayKeyring(nil)
	auth.OpenTokenRing = func() (keyring.Keyring, error) { return tokens, nil }
	authHeaderLoadToken = func(string) (auth.TokenSet, error) { return auth.TokenSet{}, auth.ErrNotFound }
	authHeaderStoreToken = func(string, auth.TokenSet) error { return errRealStore }
	loginStoreToken = func(string, auth.TokenSet) error { return errRealStore }
	loginDeleteAllTokens = func() ([]string, error) { return nil, nil }
	logoutLoadToken = func(string) (auth.TokenSet, error) { return auth.TokenSet{}, auth.ErrNotFound }
	logoutDeleteAllTokens = func() ([]string, error) { return nil, nil }
	loginDiscover = func(string) (oauthDiscovery, error) { return oauthDiscovery{}, errRealStore }
	loginRunDeviceFlow = func(auth.DeviceConfig, auth.DevicePrompter, func() time.Time, func(time.Duration)) (auth.TokenSet, error) {
		return auth.TokenSet{}, errRealStore
	}
	// The admin listener is reached only at a test's own fake: the harness's default address refuses.
	approve, pending := localAdminApprove, localAdminPending
	localAdminApprove = func(base, code, sub, clientID string) error {
		if base == localadmin.DefaultBaseURL {
			return errRealStore
		}
		return approve(base, code, sub, clientID)
	}
	localAdminPending = func(base, code string) (localadmin.Approval, error) {
		if base == localadmin.DefaultBaseURL {
			return localadmin.Approval{}, errRealStore
		}
		return pending(base, code)
	}
	// flmnt's releases and this machine's GitHub login are out of reach: no release is pinned, no login is held and the
	// release hosts refuse, so a test that fetches serves its own releases (serveReleases) and pins its own tag.
	// Docker is reached only through the stub a test puts on PATH or its own DockerOutput: the running node's exports bind
	// is read from no real daemon.
	harness.DockerOutput = func(...string) ([]byte, error) { return nil, errRealStore }
	harness.PinnedRelease = ""
	harness.GitHubToken = func() string { return "" }
	harness.ReleaseBase, harness.LatestReleaseURL, harness.ReleaseAPI = "http://127.0.0.1:9/download", "http://127.0.0.1:9/latest", "http://127.0.0.1:9/api"
	os.Exit(testhome.Run(m))
}
