package harness

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// The baseline reaches ~/.flmnt/harness from the flmnt release this CLI build names (FLMNT-ADR-013 N4 as completed by
// SL-2, 2026-12-12; founder "agreed on all", flmnt decision ec637f96): a CLI build and the node it starts are tested
// together. A fetch is always the person's `local up` (nothing cached) or `local update`.

// PinnedRelease is the flmnt release tag this build is tested with. Empty while flmnt has cut no release: `local up`
// then fetches nothing, and a checkout runs its own compose files.
var PinnedRelease = ""

// ReleaseBase is where a release's files are fetched from: <ReleaseBase>/<tag>/<asset>.
var ReleaseBase = "https://github.com/mmmnt/flmnt/releases/download"

// LatestReleaseURL answers flmnt's latest release as {"tag_name": ...}.
var LatestReleaseURL = "https://api.github.com/repos/mmmnt/flmnt/releases/latest"

// SignedAssets are the files a baseline is, each fetched with its signature: the compose file, the evidence bundle and
// the router's two files, router.json and its one configuration file, which `local up` mounts read-only under the
// volumes path's router/ (FLMNT-ADR-013 R1).
var SignedAssets = []string{"compose.yaml", "evidence.tar.gz", "router.json", "router.yaml"}

// RouterFiles are the signed assets the router mounts.
var RouterFiles = []string{"router.json", "router.yaml"}

func baselineAssets() []string {
	var all []string
	for _, asset := range SignedAssets {
		all = append(all, asset, asset+".sig")
	}
	return all
}

// releaseFile names the tag the cached baseline came from, beside it.
const releaseFile = "release"

var httpClient = &http.Client{Timeout: 60 * time.Second}

// HarnessDir is ~/.flmnt/harness, where the baseline is cached.
func HarnessDir() (string, error) {
	baseline, err := Baseline()
	if err != nil {
		return "", err
	}
	return filepath.Dir(baseline), nil
}

// CachedRelease is the tag of the cached baseline, or "" when none is cached or it predates the record.
func CachedRelease() string {
	dir, err := HarnessDir()
	if err != nil {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(dir, releaseFile))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

// FetchBaseline fetches release tag's baseline into a fresh directory beside the cache, verifies the compose file and
// the evidence bundle against flmnt's release key, and only then makes it the cache. Nothing is cached when any file
// cannot be fetched or does not verify.
func FetchBaseline(tag string) error {
	dir, err := HarnessDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return err
	}
	staging, err := os.MkdirTemp(filepath.Dir(dir), "harness-"+tag+"-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	for _, asset := range baselineAssets() {
		if err := fetch(ReleaseBase+"/"+tag+"/"+asset, filepath.Join(staging, asset)); err != nil {
			return fmt.Errorf("fetching flmnt release %s's %s: %w; nothing was cached", tag, asset, err)
		}
	}
	for _, signed := range SignedAssets {
		if err := VerifyFile(filepath.Join(staging, signed)); err != nil {
			return fmt.Errorf("flmnt release %s: %w; nothing was cached", tag, err)
		}
	}
	if err := os.WriteFile(filepath.Join(staging, releaseFile), []byte(tag+"\n"), 0o600); err != nil {
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	return os.Rename(staging, dir)
}

func fetch(url, path string) error {
	resp, err := httpClient.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered HTTP %d", url, resp.StatusCode)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, io.LimitReader(resp.Body, 256<<20)); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// LatestRelease is flmnt's latest release tag.
func LatestRelease() (string, error) {
	resp, err := httpClient.Get(LatestReleaseURL)
	if err != nil {
		return "", fmt.Errorf("asking for flmnt's latest release: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("asking for flmnt's latest release: %s answered HTTP %d", LatestReleaseURL, resp.StatusCode)
	}
	var body struct {
		TagName string `json:"tag_name"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil || body.TagName == "" {
		return "", fmt.Errorf("asking for flmnt's latest release: no tag in the answer")
	}
	return body.TagName, nil
}

// Newer reports whether tag is a later release than from: vMAJOR.MINOR.PATCH compared as numbers, the same tag never
// newer, and a tag that does not read as a version never refused on order.
func Newer(tag, from string) bool {
	if tag == from {
		return false
	}
	a, okA := versionOf(tag)
	b, okB := versionOf(from)
	if !okA || !okB {
		return true
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

func versionOf(tag string) ([3]int, bool) {
	var v [3]int
	core, _, _ := strings.Cut(strings.TrimPrefix(tag, "v"), "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return v, false
		}
		v[i] = n
	}
	return v, true
}
