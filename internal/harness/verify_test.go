package harness

import (
	"os"
	"path/filepath"
	"testing"
)

// testdata/cosign holds a file signed by `cosign sign-blob --tlog-upload=false --output-signature`, the release job's
// own command, with a throwaway key made by `cosign generate-key-pair`, whose private half was discarded.
func TestVerifyFileAcceptsWhatCosignSignBlobWritesUnderItsKey(t *testing.T) {
	pub, err := os.ReadFile(filepath.Join("testdata", "cosign", "cosign.pub"))
	if err != nil {
		t.Fatal(err)
	}
	orig := TrustedKey
	TrustedKey = string(pub)
	t.Cleanup(func() { TrustedKey = orig })
	if err := VerifyFile(filepath.Join("testdata", "cosign", "compose.yaml")); err != nil {
		t.Fatalf("cosign's own signature did not verify: %v", err)
	}
}

// testdata/release-key holds a file signed by flmnt's current release key, the pair rotated 2026-12-12 whose public
// half is mmmnt/flmnt's ci/signing/flmnt.pub: the key the CLI embeds must be that key, so a baseline it signs runs.
func TestTheEmbeddedReleaseKeyVerifiesAFileFlmntsCurrentReleaseKeySigned(t *testing.T) {
	if TrustedKey != flmntReleaseKey {
		t.Fatal("TrustedKey is not the embedded release key")
	}
	if err := VerifyFile(filepath.Join("testdata", "release-key", "probe.txt")); err != nil {
		t.Fatalf("the embedded key does not verify flmnt's current release key: %v", err)
	}
}
