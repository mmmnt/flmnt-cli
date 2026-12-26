#!/usr/bin/env bash
# Renders internal/harness/testdata/stacks/ and internal/harness/testdata/release.json from the release this CLI
# pins, as flmnt's harness_definition.rs renders them: Compose itself stacks each of flmnt's tests/stacks fixtures
# (FLMNT-SEC-16) on the release's own compose.yaml, the base `flmnt local up` stacks a checkout's files on
# (FLMNT-ADR-013 SL-2; the release, not the bare baseline, since FLMNT-SCAF-38).
#
# A fixture's roots stand under the home /HOME: ~/.flmnt/volumes and ~/.flmnt/exports by default, or the fixture's own
# x-flmnt-roots, each relative to /HOME. baseline.json is the release alone under the default roots, and
# baseline-<fixture>.json the release alone under the roots a fixture declares. release.json is the release alone with
# the volumes path /VOLUMES and the exports folder /EXPORTS.
#
#   scripts/render-fixture-stacks.sh <flmnt checkout> <tag>
#
# The checkout supplies tests/stacks at <tag>; the release's compose.yaml is downloaded with gh and its signature
# checked against the CLI's embedded flmnt.pub before anything is rendered.
set -euo pipefail

checkout=${1:?the flmnt checkout}
tag=${2:?the release tag}
here=$(cd "$(dirname "$0")/.." && pwd)
out="$here/internal/harness/testdata/stacks"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

gh release download "$tag" -R mmmnt/flmnt -p compose.yaml -p compose.yaml.sig -D "$work"
cosign verify-blob --key "$here/internal/harness/flmnt.pub" --signature "$work/compose.yaml.sig" \
  --insecure-ignore-tlog=true "$work/compose.yaml"
git -C "$checkout" archive "$tag" tests/stacks | tar -x -C "$work"

# render <volumes> <exports> <output> [fixture]
render() {
  local files=(-f "$work/compose.yaml")
  [ -n "${4:-}" ] && files+=(-f "$4")
  (cd "$work" && FLMNT_VOLUMES_PATH="$1" FLMNT_EXPORTS_PATH="$2" FLMNT_UID=1000 FLMNT_GID=1000 \
    docker compose "${files[@]}" config --format json) > "$3"
}

# root_of <rendered stack> <key> <default>: the fixture's x-flmnt-roots.<key> under /HOME, which Compose keeps in its
# rendering, else the default
root_of() {
  local value
  value=$(jq -r --arg k "$2" '."x-flmnt-roots"[$k] // empty' "$1")
  echo "/HOME/${value:-$3}"
}

rm -f "$out"/*.json
render /HOME/.flmnt/volumes /HOME/.flmnt/exports "$out/baseline.json"
for fixture in "$work"/tests/stacks/*.yaml; do
  name=$(basename "$fixture" .yaml)
  render /HOME/.flmnt/volumes /HOME/.flmnt/exports "$out/$name.json" "$fixture"
  volumes=$(root_of "$out/$name.json" volumes .flmnt/volumes)
  exports=$(root_of "$out/$name.json" exports .flmnt/exports)
  if [ "$volumes" != /HOME/.flmnt/volumes ] || [ "$exports" != /HOME/.flmnt/exports ]; then
    render "$volumes" "$exports" "$out/$name.json" "$fixture"
    render "$volumes" "$exports" "$out/baseline-$name.json"
  fi
done
render /VOLUMES /EXPORTS "$here/internal/harness/testdata/release.json"
