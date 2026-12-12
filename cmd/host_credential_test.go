package cmd

import (
	"crypto/sha256"
	"encoding/hex"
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

func hostCredentialHashFile(volumes string) string {
	return filepath.Join(volumes, "secrets", "flmnt-host-credential")
}

func hashOf(cred string) string {
	sum := sha256.Sum256([]byte(cred))
	return hex.EncodeToString(sum[:])
}

// assertNoHashFile: the node's copy of the hash is handed to compose at each start, never written (SL-1).
func assertNoHashFile(t *testing.T) {
	t.Helper()
	path := hostCredentialHashFile(filepath.Join(os.Getenv("HOME"), ".flmnt", "volumes"))
	if _, err := os.Stat(path); err == nil {
		t.Fatalf("%s was written: the node's secrets reach compose from the keychain, never a file", path)
	}
}

func TestLoginLocalWritesNoFileForTheNode(t *testing.T) {
	stubLocalLoginSeams(t)
	stubIdentityRing(t)
	deviceFlowNeverRuns(t)
	t.Chdir(t.TempDir())
	if _, err := runLogin(t, "--local"); err != nil {
		t.Fatal(err)
	}
	assertNoHashFile(t)
}

func TestLoginLocalKeepsAHeldHostCredential(t *testing.T) {
	stubLocalLoginSeams(t)
	stubIdentityRing(t)
	deviceFlowNeverRuns(t)
	t.Chdir(t.TempDir())
	held, _, err := identity.EnsureHostCredential()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runLogin(t, "--local"); err != nil {
		t.Fatal(err)
	}
	if got := heldHostCredential(t); got != held {
		t.Fatal("a login replaced the held host credential")
	}
	assertNoHashFile(t)
}

func TestLoginLocalRotateReplacesTheHostCredentialAndSaysCoreMustRestart(t *testing.T) {
	stubLocalLoginSeams(t)
	stubIdentityRing(t)
	deviceFlowNeverRuns(t)
	t.Chdir(t.TempDir())
	old, _, err := identity.EnsureHostCredential()
	if err != nil {
		t.Fatal(err)
	}
	out, err := runLogin(t, "--local", "--rotate")
	if err != nil {
		t.Fatal(err)
	}
	cred := heldHostCredential(t)
	if cred == old || !hostCredentialShape.MatchString(cred) {
		t.Fatal("--rotate kept the old host credential")
	}
	assertNoHashFile(t)
	// a restart keeps the secret a container holds; a re-created core reads the new hash (SL-1)
	if !strings.Contains(out, "Host credential rotated: re-create core (`flmnt local compose up -d --force-recreate flmnt-core`)") || strings.Contains(out, cred) {
		t.Fatalf("%q", out)
	}
}

func TestLocalUpHandsComposeTheHeldHostCredentialsHashAndWritesNoFile(t *testing.T) {
	stubIdentityRing(t)
	cred, _, err := identity.EnsureHostCredential()
	if err != nil {
		t.Fatal(err)
	}
	volumes := t.TempDir()
	dump := composeEnv(t)
	if _, _, err := runLocalHarness(t, `{"compose_files":["compose.yaml"],"volumes_path":"`+volumes+`"}`, "up"); err != nil {
		t.Fatal(err)
	}
	if got := handed(t, dump)["FLMNT_SECRET_HOST_CREDENTIAL"]; got != hashOf(cred) {
		t.Fatalf("compose was handed FLMNT_SECRET_HOST_CREDENTIAL=%q, want the credential's lower-case hex SHA-256", got)
	}
	if _, err := os.Stat(hostCredentialHashFile(volumes)); err == nil {
		t.Fatal("the hash was written to a file")
	}
}
