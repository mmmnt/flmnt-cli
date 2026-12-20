#!/usr/bin/env bash
# Vendors flmnt's committed subgraph SDL, byte for byte, from the release this build is tested with
# (internal/harness/release.go PinnedRelease), and records its digest beside it (rank 204, EXT-05). The door's contract
# test validates every document the CLI sends against it; the drift test holds the copy to the pinned release.
# Needs a GitHub login with access to mmmnt/flmnt (`gh auth login`).
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
tag="$(sed -n 's/^var PinnedRelease = "\(.*\)"$/\1/p' "$root/internal/harness/release.go")"
[ -n "$tag" ] || { echo "no PinnedRelease in internal/harness/release.go" >&2; exit 1; }
path="crates/flmnt-core/src/features/subgraph/subgraph.graphql"
out="$root/internal/door/testdata"
gh api -H "Accept: application/vnd.github.raw" "repos/mmmnt/flmnt/contents/$path?ref=$tag" > "$out/subgraph.graphql"
sum="$(shasum -a 256 "$out/subgraph.graphql" | cut -d' ' -f1)"
printf '{\n  "repository": "mmmnt/flmnt",\n  "tag": "%s",\n  "path": "%s",\n  "sha256": "%s"\n}\n' "$tag" "$path" "$sum" > "$out/subgraph.source"
echo "vendored $path at $tag (sha256 $sum)"
