package door

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"

	"github.com/mmmnt/flmnt-cli/v2/internal/harness"
)

// sdlSource is testdata/subgraph.source: where the vendored SDL was taken from, and the SHA-256 of that file's bytes at
// that tag. scripts/refresh-door-sdl.sh writes both files from flmnt's release tag.
type sdlSource struct {
	Repository string `json:"repository"`
	Tag        string `json:"tag"`
	Path       string `json:"path"`
	SHA256     string `json:"sha256"`
}

/*
Rank 204 (EXT-05, audit P-1): the door's SDL is vendored byte for byte from the flmnt release this build is tested with
(harness.PinnedRelease), so a document the CLI sends is checked against what that release's router serves. The vendored
copy once pinned a main commit (770d7de) that lacked startRebuild and the result subscriptions, and nothing said so. A
test cannot reach GitHub, so the release's file is named by its digest: bumping the pinned release without refreshing
the copy fails, and so does a copy edited by hand.
*/
func TestTheVendoredSDLIsTheBytesOfThePinnedReleasesFile(t *testing.T) {
	raw, err := os.ReadFile("testdata/subgraph.source")
	if err != nil {
		t.Fatal(err)
	}
	var src sdlSource
	if err := json.Unmarshal(raw, &src); err != nil {
		t.Fatalf("testdata/subgraph.source: %v", err)
	}
	if src.Repository != "mmmnt/flmnt" || src.Path != "crates/flmnt-core/src/features/subgraph/subgraph.graphql" {
		t.Fatalf("the SDL is vendored from %s:%s, not flmnt's committed subgraph SDL", src.Repository, src.Path)
	}
	if src.Tag != harness.PinnedRelease {
		t.Fatalf("the SDL is vendored from %s, but this build is tested with %s: run scripts/refresh-door-sdl.sh", src.Tag, harness.PinnedRelease)
	}
	sdl, err := os.ReadFile("testdata/subgraph.graphql")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(sdl)
	if got := hex.EncodeToString(sum[:]); got != src.SHA256 {
		t.Fatalf("testdata/subgraph.graphql is not the bytes of %s at %s (sha256 %s, the release's %s): run scripts/refresh-door-sdl.sh", src.Path, src.Tag, got, src.SHA256)
	}
}
