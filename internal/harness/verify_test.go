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
