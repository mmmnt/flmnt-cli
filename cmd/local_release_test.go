package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mmmnt/flmnt-cli/v2/internal/harness"
)

// releaseServer stands in for flmnt's releases: GET /download/<tag>/<asset> serves that release's files, and GET
// /latest answers {"tag_name": latest}. Every file is signed by a throwaway key the test trusts in place of flmnt's;
// no real release is ever fetched or made.
type releaseServer struct {
	files   map[string][]byte // "<tag>/<asset>"
	latest  string
	private bool   // a private repository's release: the download URL and the latest answer 404 without the token
	token   string // the GitHub login this machine holds, or "" for none
	seen    []string
}

func (r *releaseServer) authorized(req *http.Request) bool {
	return r.token != "" && req.Header.Get("Authorization") == "Bearer "+r.token
}

func (r *releaseServer) publish(t *testing.T, s signer, tag, compose string) {
	t.Helper()
	for name, body := range map[string][]byte{
		"compose.yaml":    []byte(compose),
		"evidence.tar.gz": []byte("evidence " + tag),
		"router.json":     []byte(`{"version":"` + tag + `"}`),
		"router.yaml":     []byte("listen_addr: 127.0.0.1:4010 # " + tag + "\n"),
	} {
		r.files[tag+"/"+name] = body
		r.files[tag+"/"+name+".sig"] = s.sign(t, body)
	}
}

func serveReleases(t *testing.T) *releaseServer {
	t.Helper()
	r := &releaseServer{files: map[string][]byte{}}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.seen = append(r.seen, req.URL.Path)
		path := req.URL.Path
		switch {
		case path == "/latest":
			if r.private && !r.authorized(req) {
				http.NotFound(w, req)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"tag_name": r.latest})
		case strings.HasPrefix(path, "/api/releases/tags/"):
			tag := strings.TrimPrefix(path, "/api/releases/tags/")
			if !r.authorized(req) {
				http.NotFound(w, req)
				return
			}
			var assets []map[string]string
			for key := range r.files {
				if name, ok := strings.CutPrefix(key, tag+"/"); ok {
					assets = append(assets, map[string]string{"name": name, "url": srv.URL + "/api/assets/" + key})
				}
			}
			if assets == nil {
				http.NotFound(w, req)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"tag_name": tag, "assets": assets})
		case strings.HasPrefix(path, "/api/assets/"):
			body, ok := r.files[strings.TrimPrefix(path, "/api/assets/")]
			if !ok || !r.authorized(req) || req.Header.Get("Accept") != "application/octet-stream" {
				http.NotFound(w, req)
				return
			}
			_, _ = w.Write(body)
		default:
			body, ok := r.files[strings.TrimPrefix(path, "/download/")]
			if !ok || r.private {
				http.NotFound(w, req)
				return
			}
			_, _ = w.Write(body)
		}
	}))
	t.Cleanup(srv.Close)
	base, latest, api, token := harness.ReleaseBase, harness.LatestReleaseURL, harness.ReleaseAPI, harness.GitHubToken
	harness.ReleaseBase, harness.LatestReleaseURL, harness.ReleaseAPI = srv.URL+"/download", srv.URL+"/latest", srv.URL+"/api"
	harness.GitHubToken = func() string { return r.token }
	t.Cleanup(func() {
		harness.ReleaseBase, harness.LatestReleaseURL, harness.ReleaseAPI, harness.GitHubToken = base, latest, api, token
	})
	return r
}

func TestLocalUpFetchesAPrivateReleaseThroughGitHubsAPIWithThisMachinesLoginAndRuns(t *testing.T) {
	release := newSigner(t)
	trust(t, release)
	releases := serveReleases(t)
	releases.private, releases.token = true, "gho_machine_login"
	releases.publish(t, release, "v0.9.0-test", "services: {}\n")
	pinRelease(t, "v0.9.0-test")
	composeRenders(t, "baseline")
	out, home, err := runLocalHarness(t, "", "up")
	if err != nil || !strings.HasSuffix(out, "up -d --wait --wait-timeout 200\n") {
		t.Fatalf("local up of a private release with a login: %q (%v)", out, err)
	}
	for _, name := range []string{"compose.yaml", "evidence.tar.gz.sig", "router.yaml"} {
		got, err := os.ReadFile(filepath.Join(home, ".flmnt", "harness", name))
		if err != nil || string(got) != string(releases.files["v0.9.0-test/"+name]) {
			t.Fatalf("%s was not cached from the private release: %q (%v)", name, got, err)
		}
	}
	for _, p := range releases.seen {
		if strings.HasPrefix(p, "/download/") {
			t.Fatalf("with a login the anonymous download was asked: %v", releases.seen)
		}
	}
}

func TestLocalUpNeverWritesThisMachinesGitHubLoginToDisk(t *testing.T) {
	release := newSigner(t)
	trust(t, release)
	releases := serveReleases(t)
	releases.private, releases.token = true, "gho_never_on_disk_7f3a"
	releases.publish(t, release, "v0.9.0-test", "services: {}\n")
	pinRelease(t, "v0.9.0-test")
	composeRenders(t, "baseline")
	_, home, err := runLocalHarness(t, "", "up")
	if err != nil {
		t.Fatal(err)
	}
	_ = filepath.Walk(home, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		if body, _ := os.ReadFile(path); strings.Contains(string(body), releases.token) {
			t.Fatalf("the GitHub login was written to %s", path)
		}
		return nil
	})
}

func TestLocalUpWithoutALoginSaysTheReleaseIsPrivateAndHowToSignInAndCachesNothing(t *testing.T) {
	release := newSigner(t)
	trust(t, release)
	releases := serveReleases(t)
	releases.private = true
	releases.publish(t, release, "v0.9.0-test", "services: {}\n")
	pinRelease(t, "v0.9.0-test")
	out, home, err := runLocalHarness(t, "", "up")
	if err == nil || out != "" {
		t.Fatalf("local up of a private release with no login: %q (%v)", out, err)
	}
	for _, want := range []string{"v0.9.0-test", "gh auth login", "GH_TOKEN", "nothing was cached"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("the refusal does not say %q: %v", want, err)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".flmnt", "harness")); err == nil {
		t.Fatal("a private release with no login cached something")
	}
}

func TestLocalUpdateFindsAPrivateReleasesLatestTagWithThisMachinesLogin(t *testing.T) {
	release := newSigner(t)
	trust(t, release)
	releases := serveReleases(t)
	releases.private, releases.token = true, "gho_machine_login"
	releases.publish(t, release, "v0.9.0-test", "services: {}\n")
	releases.latest = "v0.9.0-test"
	if tag, err := harness.LatestRelease(); err != nil || tag != "v0.9.0-test" {
		t.Fatalf("the latest private release with a login: %q (%v)", tag, err)
	}
}

func pinRelease(t *testing.T, tag string) {
	t.Helper()
	orig := harness.PinnedRelease
	harness.PinnedRelease = tag
	t.Cleanup(func() { harness.PinnedRelease = orig })
}

func TestLocalUpWithNothingCachedFetchesThePinnedReleaseVerifiesItCachesItAndRuns(t *testing.T) {
	release := newSigner(t)
	trust(t, release)
	releases := serveReleases(t)
	releases.publish(t, release, "v0.9.0-test", "services: {}\n")
	pinRelease(t, "v0.9.0-test")
	composeRenders(t, "baseline")
	out, home, err := runLocalHarness(t, "", "up")
	baseline := filepath.Join(home, ".flmnt", "harness", "compose.yaml")
	if err != nil || !strings.HasSuffix(out, "compose -f "+baseline+" up -d --wait --wait-timeout 200\n") {
		t.Fatalf("local up with nothing cached: %q (%v)", out, err)
	}
	for _, name := range []string{"compose.yaml", "compose.yaml.sig", "evidence.tar.gz", "evidence.tar.gz.sig", "router.json", "router.json.sig", "router.yaml", "router.yaml.sig"} {
		got, err := os.ReadFile(filepath.Join(home, ".flmnt", "harness", name))
		if err != nil || string(got) != string(releases.files["v0.9.0-test/"+name]) {
			t.Fatalf("%s was not cached as the release serves it: %q (%v)", name, got, err)
		}
	}
}

func TestLocalUpPutsTheReleasesRouterFilesUnderTheVolumesPathsRouterDirectoryForTheRouterToMount(t *testing.T) {
	release := newSigner(t)
	trust(t, release)
	releases := serveReleases(t)
	releases.publish(t, release, "v0.9.0-test", "services: {}\n")
	pinRelease(t, "v0.9.0-test")
	composeRenders(t, "baseline")
	if _, home, err := runLocalHarness(t, "", "up"); err != nil {
		t.Fatal(err)
	} else {
		for _, name := range []string{"router.json", "router.yaml"} {
			path := filepath.Join(home, ".flmnt", "volumes", "router", name)
			got, err := os.ReadFile(path)
			if err != nil || string(got) != string(releases.files["v0.9.0-test/"+name]) {
				t.Fatalf("%s is not the release's under the volumes path: %q (%v)", name, got, err)
			}
			if info, _ := os.Stat(path); info.Mode().Perm() != 0o644 {
				t.Fatalf("%s is %v, not readable by the router's user", name, info.Mode().Perm())
			}
		}
	}
}

func TestLocalUpCachesNothingWhenTheFetchedRouterConfigurationIsNotSignedByFlmnt(t *testing.T) {
	release := newSigner(t)
	trust(t, release)
	releases := serveReleases(t)
	releases.publish(t, release, "v0.9.0-test", "services: {}\n")
	releases.files["v0.9.0-test/router.yaml.sig"] = newSigner(t).sign(t, releases.files["v0.9.0-test/router.yaml"])
	pinRelease(t, "v0.9.0-test")
	out, home, err := runLocalHarness(t, "", "up")
	if err == nil || out != "" || !strings.Contains(err.Error(), "router.yaml") || !strings.Contains(err.Error(), "nothing was cached") {
		t.Fatalf("local up with a router configuration another key signed: %q (%v)", out, err)
	}
	if _, err := os.Stat(filepath.Join(home, ".flmnt", "harness")); err == nil {
		t.Fatal("a release whose router configuration did not verify was cached")
	}
}

func TestLocalUpCachesNothingAndRunsNothingWhenTheFetchedBaselineIsNotSignedByFlmnt(t *testing.T) {
	trust(t, newSigner(t))
	releases := serveReleases(t)
	releases.publish(t, newSigner(t), "v0.9.0-test", "services: {}\n")
	pinRelease(t, "v0.9.0-test")
	out, home, err := runLocalHarness(t, "", "up")
	if err == nil || out != "" {
		t.Fatalf("local up ran a fetched baseline another key signed: %q (%v)", out, err)
	}
	if !strings.Contains(err.Error(), "v0.9.0-test") || !strings.Contains(err.Error(), "compose.yaml") || !strings.Contains(err.Error(), "nothing was cached") {
		t.Fatalf("the refusal does not name the release, the file and that nothing was cached: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".flmnt", "harness")); err == nil {
		t.Fatal("a baseline that did not verify was cached")
	}
}

func TestLocalUpNamesTheFileItCouldNotFetchAndCachesNothing(t *testing.T) {
	release := newSigner(t)
	trust(t, release)
	releases := serveReleases(t)
	releases.publish(t, release, "v0.9.0-test", "services: {}\n")
	delete(releases.files, "v0.9.0-test/evidence.tar.gz.sig")
	pinRelease(t, "v0.9.0-test")
	out, home, err := runLocalHarness(t, "", "up")
	if err == nil || out != "" || !strings.Contains(err.Error(), "evidence.tar.gz.sig") || !strings.Contains(err.Error(), "404") {
		t.Fatalf("local up with a release missing a file: %q (%v)", out, err)
	}
	if _, err := os.Stat(filepath.Join(home, ".flmnt", "harness")); err == nil {
		t.Fatal("a partial release was cached")
	}
}

func TestLocalUpWithNothingCachedNoComposeFilesAndNoPinnedReleaseSaysThisBuildNamesNone(t *testing.T) {
	pinRelease(t, "")
	out, _, err := runLocalHarness(t, `{}`, "up")
	if err == nil || out != "" || !strings.Contains(err.Error(), "this CLI build names no flmnt release") {
		t.Fatalf("local up with nothing to run: %q (%v)", out, err)
	}
}

// cachedFrom gives the HOME runLocalHarness makes the baseline of release tag, fetched as `local up` fetches it.
func cachedFrom(t *testing.T, tag string) {
	t.Helper()
	withBaseline(t, func(t *testing.T, home string) {
		if err := harness.FetchBaseline(tag); err != nil {
			t.Fatal(err)
		}
	})
}

func TestLocalUpdateMovesTheCachedBaselineToFlmntsLatestReleaseVerifiedTheSameWay(t *testing.T) {
	release := newSigner(t)
	trust(t, release)
	releases := serveReleases(t)
	releases.publish(t, release, "v0.9.0-test", "services: {}\n")
	releases.publish(t, release, "v0.10.0-test", "services: {} # newer\n")
	releases.latest = "v0.10.0-test"
	cachedFrom(t, "v0.9.0-test")
	out, home, err := runLocalHarness(t, "", "update")
	if err != nil || !strings.Contains(out, "v0.9.0-test") || !strings.Contains(out, "v0.10.0-test") {
		t.Fatalf("local update: %q (%v)", out, err)
	}
	got, _ := os.ReadFile(filepath.Join(home, ".flmnt", "harness", "compose.yaml"))
	if string(got) != "services: {} # newer\n" {
		t.Fatalf("the cache holds %q, not the newer release's compose file", got)
	}
}

func TestLocalUpdateKeepsTheCachedBaselineWhenTheNewerReleaseDoesNotVerify(t *testing.T) {
	release := newSigner(t)
	trust(t, release)
	releases := serveReleases(t)
	releases.publish(t, release, "v0.9.0-test", "services: {}\n")
	releases.publish(t, newSigner(t), "v0.10.0-test", "services: {} # forged\n")
	releases.latest = "v0.10.0-test"
	cachedFrom(t, "v0.9.0-test")
	_, home, err := runLocalHarness(t, "", "update")
	if err == nil || !strings.Contains(err.Error(), "v0.10.0-test") || !strings.Contains(err.Error(), "not signed by flmnt's release key") {
		t.Fatalf("local update to a release another key signed: %v", err)
	}
	got, _ := os.ReadFile(filepath.Join(home, ".flmnt", "harness", "compose.yaml"))
	if string(got) != "services: {}\n" || harness.CachedRelease() != "v0.9.0-test" {
		t.Fatalf("the cached baseline was replaced: %q, release %q", got, harness.CachedRelease())
	}
}

func TestLocalUpdateRefusesAReleaseThatIsNotNewerThanTheCachedOne(t *testing.T) {
	release := newSigner(t)
	trust(t, release)
	releases := serveReleases(t)
	releases.publish(t, release, "v0.9.0-test", "services: {}\n")
	releases.publish(t, release, "v0.8.0-test", "services: {} # older\n")
	for _, tag := range []string{"v0.9.0-test", "v0.8.0-test"} {
		releases.latest = tag
		cachedFrom(t, "v0.9.0-test")
		_, home, err := runLocalHarness(t, "", "update")
		if err == nil || !strings.Contains(err.Error(), "not newer") {
			t.Fatalf("local update to %s from v0.9.0-test: %v", tag, err)
		}
		if got, _ := os.ReadFile(filepath.Join(home, ".flmnt", "harness", "compose.yaml")); string(got) != "services: {}\n" {
			t.Fatalf("the cached baseline was replaced by %s", tag)
		}
	}
}
