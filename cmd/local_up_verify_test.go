package cmd

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mmmnt/flmnt-cli/v2/internal/harness"
)

// signer is a throwaway P-256 key, the kind `cosign generate-key-pair` makes, standing in for a release key.
type signer struct{ key *ecdsa.PrivateKey }

func newSigner(t *testing.T) signer {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return signer{k}
}

// sign is what `cosign sign-blob --output-signature` writes: the base64 ASN.1 ECDSA signature of the blob's SHA-256.
func (s signer) sign(t *testing.T, blob []byte) []byte {
	t.Helper()
	sum := sha256.Sum256(blob)
	sig, err := ecdsa.SignASN1(rand.Reader, s.key, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	return []byte(base64.StdEncoding.EncodeToString(sig))
}

func (s signer) publicPEM(t *testing.T) string {
	t.Helper()
	der, err := x509.MarshalPKIXPublicKey(&s.key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
}

// cacheBaseline writes a baseline and its evidence bundle under home's ~/.flmnt/harness, each signed by s.
func cacheBaseline(t *testing.T, home string, s signer) string {
	t.Helper()
	dir := filepath.Join(home, ".flmnt", "harness")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string][]byte{"compose.yaml": []byte("services: {}\n"), "evidence.tar.gz": []byte("evidence"), "router.json": []byte("{}"), "router.yaml": []byte("version: \"1\"\n")} {
		write(t, filepath.Join(dir, name), body)
		write(t, filepath.Join(dir, name+".sig"), s.sign(t, body))
	}
	return dir
}

func write(t *testing.T, path string, body []byte) {
	t.Helper()
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
}

func withBaseline(t *testing.T, prepare func(t *testing.T, home string)) {
	t.Helper()
	orig := beforeLocalHarness
	beforeLocalHarness = prepare
	t.Cleanup(func() { beforeLocalHarness = orig })
}

func TestLocalUpRefusesACachedBaselineSignedByAKeyThatIsNotFlmntsAndRunsNothing(t *testing.T) {
	withBaseline(t, func(t *testing.T, home string) { cacheBaseline(t, home, newSigner(t)) })
	out, _, err := runLocalHarness(t, "", "up")
	if err == nil || out != "" {
		t.Fatalf("local up ran a baseline flmnt's release key did not sign: %q (%v)", out, err)
	}
	if !strings.Contains(err.Error(), "compose.yaml") || !strings.Contains(err.Error(), "flmnt's release key") {
		t.Fatalf("the refusal does not name the file and the key: %v", err)
	}
}

func TestLocalUpRefusesACachedBaselineWhoseRouterFileWasReplacedAfterTheFetchAndRunsNothing(t *testing.T) {
	release := newSigner(t)
	trust(t, release)
	for _, name := range []string{"router.json", "router.yaml"} {
		withBaseline(t, func(t *testing.T, home string) {
			dir := cacheBaseline(t, home, release)
			write(t, filepath.Join(dir, name), []byte("replaced after the fetch"))
		})
		out, _, err := runLocalHarness(t, "", "up")
		if err == nil || out != "" || !strings.Contains(err.Error(), name) {
			t.Fatalf("local up ran with a %s the release key did not sign: %q (%v)", name, out, err)
		}
	}
}

func trust(t *testing.T, s signer) {
	t.Helper()
	orig := harness.TrustedKey
	harness.TrustedKey = s.publicPEM(t)
	t.Cleanup(func() { harness.TrustedKey = orig })
}

func TestLocalUpRefusesACachedBaselineWhoseEvidenceBundleDoesNotVerifyAndRunsNothing(t *testing.T) {
	release := newSigner(t)
	trust(t, release)
	withBaseline(t, func(t *testing.T, home string) {
		dir := cacheBaseline(t, home, release)
		write(t, filepath.Join(dir, "evidence.tar.gz"), []byte("evidence, replaced after the fetch"))
	})
	out, _, err := runLocalHarness(t, "", "up")
	if err == nil || out != "" || !strings.Contains(err.Error(), "evidence.tar.gz") {
		t.Fatalf("local up ran with an evidence bundle the release key did not sign: %q (%v)", out, err)
	}
}

func TestLocalUpRunsACachedBaselineAndEvidenceBundleTheReleaseKeySigned(t *testing.T) {
	release := newSigner(t)
	trust(t, release)
	withBaseline(t, func(t *testing.T, home string) { cacheBaseline(t, home, release) })
	composeRenders(t, "baseline")
	out, home, err := runLocalHarness(t, "", "up")
	want := "compose -f " + filepath.Join(home, ".flmnt", "harness", "compose.yaml") + " up -d --wait --wait-timeout 200\n"
	if err != nil || !strings.HasSuffix(out, want) {
		t.Fatalf("local up on a signed baseline: %q (%v), want docker %q", out, err, want)
	}
}

func TestLocalUpRefusesACachedBaselineWithNoSignatureBesideItAndRunsNothing(t *testing.T) {
	release := newSigner(t)
	trust(t, release)
	withBaseline(t, func(t *testing.T, home string) {
		dir := cacheBaseline(t, home, release)
		if err := os.Remove(filepath.Join(dir, "compose.yaml.sig")); err != nil {
			t.Fatal(err)
		}
	})
	out, _, err := runLocalHarness(t, "", "up")
	if err == nil || out != "" || !strings.Contains(err.Error(), "no signature beside it") {
		t.Fatalf("local up ran an unsigned baseline: %q (%v)", out, err)
	}
}
