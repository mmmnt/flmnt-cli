package cmd

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/mmmnt/flmnt-cli/v2/internal/identity"
)

// The host credential's custody (HA-1, flmnt decision fecb5495, "OS keychain"): `login --local` mints it into the
// identity's own keyring, never a file, and writes only its SHA-256 to the node's secrets folder. Every test here
// runs on an in-memory keyring (stubIdentityRing), never the real login keychain.

var hostCredentialShape = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`) // contracts/provenance/host-credential.schema.json

func heldHostCredential(t *testing.T) string {
	t.Helper()
	cred, err := identity.HostCredential()
	if err != nil {
		t.Fatalf("no host credential held: %v", err)
	}
	return cred
}

func assertNoFileHolds(t *testing.T, dir, secret string) {
	t.Helper()
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		raw, _ := os.ReadFile(path)
		if strings.Contains(string(raw), secret) {
			t.Errorf("%s holds the host credential", path)
		}
		return nil
	})
}

func TestLoginLocalMintsTheHostCredentialIntoTheKeychainAndNoFile(t *testing.T) {
	stubLocalLoginSeams(t)
	stubIdentityRing(t)
	deviceFlowNeverRuns(t)
	if _, err := runLogin(t, "--local"); err != nil {
		t.Fatal(err)
	}
	cred := heldHostCredential(t)
	if !hostCredentialShape.MatchString(cred) {
		t.Fatalf("%q is not shaped as host-credential.schema.json says", cred)
	}
	assertNoFileHolds(t, os.Getenv("HOME"), cred)
}
