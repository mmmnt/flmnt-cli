package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/mmmnt/flmnt-cli/v2/internal/connect"
	"github.com/mmmnt/flmnt-cli/v2/internal/identity"
)

const (
	guestSub  = "local_9c0d1e2f-3a4b-4c5d-8e6f-7a8b9c0d1e2f"
	guestCode = "ABCDE-FGHJK-MNPQR-STVWX"
)

// fakeHost stands for a host's published MCP url: it answers every request with status and body and keeps
// each request it was sent.
type fakeHost struct {
	origin   string
	mu       sync.Mutex
	requests []*http.Request
	bodies   []string
}

func newFakeHost(t *testing.T, status int, body string) *fakeHost {
	t.Helper()
	h := &fakeHost{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		h.mu.Lock()
		h.requests = append(h.requests, r)
		h.bodies = append(h.bodies, string(raw))
		h.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	h.origin = srv.URL
	return h
}

func (h *fakeHost) calls() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.requests)
}

// setupAsGuest runs `flmnt setup` in a fresh project directory on a machine that has connected to origin with
// guestCode. prep runs in that directory first.
func setupAsGuest(t *testing.T, origin string, prep func(dir string), args ...string) (dir, stdout, stderr string, err error) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	dir = t.TempDir()
	t.Chdir(dir)
	t.Setenv("FLMNT_GRAPHQL_ENDPOINT", "")
	t.Setenv("FILAMENT_GRAPHQL_ENDPOINT", "")
	t.Setenv("FLMNT_SERVER_URL", "")
	t.Setenv("QUORUM_SERVER_URL", "")
	if err := connect.Record(connect.Host{ServerURL: origin, Code: guestCode}); err != nil {
		t.Fatal(err)
	}
	if prep != nil {
		prep(dir)
	}
	resetFlags(rootCmd)
	resetFlags(setupCmd)
	t.Cleanup(func() { setupCmd.SilenceErrors = false })
	var out, errb bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&errb)
	rootCmd.SetArgs(append([]string{"setup", "--server-url", origin}, args...))
	err = rootCmd.Execute()
	return dir, out.String(), errb.String(), err
}

func entries(t *testing.T, dir string) []string {
	t.Helper()
	des, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, de := range des {
		names = append(names, de.Name())
	}
	return names
}

func TestGuestSetupWithNoLocalIdentityIsRefusedAndSendsAndWritesNothing(t *testing.T) {
	withIdentity(t, identity.Identity{}, errors.New("no local identity"))
	host := newFakeHost(t, 201, `{"connectionId":"c","token":"t"}`)
	dir, _, stderr, err := setupAsGuest(t, host.origin, nil)
	if !errors.Is(err, errReported) || !strings.HasPrefix(stderr, "LOCAL_IDENTITY_REQUIRED: ") {
		t.Fatalf("%v: %q", err, stderr)
	}
	if host.calls() != 0 {
		t.Fatalf("the host was called %d times", host.calls())
	}
	if names := entries(t, dir); len(names) != 0 {
		t.Fatalf("written: %v", names)
	}
}

func TestGuestSetupWithAProjectOrACorpusProjectIsAUsageErrorAndSendsAndWritesNothing(t *testing.T) {
	withIdentity(t, identity.Identity{Sub: guestSub}, nil)
	for _, flag := range []string{"--project", "--corpus-project"} {
		host := newFakeHost(t, 201, `{"connectionId":"c","token":"t"}`)
		dir, _, stderr, err := setupAsGuest(t, host.origin, nil, flag, "lab book")
		if err == nil || !strings.Contains(err.Error()+stderr, flag) {
			t.Fatalf("%s: %v: %q", flag, err, stderr)
		}
		if host.calls() != 0 {
			t.Fatalf("%s: the host was called %d times", flag, host.calls())
		}
		if names := entries(t, dir); len(names) != 0 {
			t.Fatalf("%s: written: %v", flag, names)
		}
	}
}

func TestGuestSetupWhereGitTracksMCPJSONIsRefusedWithTheRemedyAndSendsAndWritesNothing(t *testing.T) {
	withIdentity(t, identity.Identity{Sub: guestSub}, nil)
	host := newFakeHost(t, 201, `{"connectionId":"c","token":"t"}`)
	dir, _, stderr, err := setupAsGuest(t, host.origin, func(dir string) {
		if err := os.WriteFile(".mcp.json", []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{{"init", "-q"}, {"add", ".mcp.json"}} {
			if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v %s", args, err, out)
			}
		}
	})
	if !errors.Is(err, errReported) || !strings.Contains(stderr, "git rm --cached .mcp.json") {
		t.Fatalf("%v: %q", err, stderr)
	}
	if host.calls() != 0 {
		t.Fatalf("the host was called %d times", host.calls())
	}
	if raw, _ := os.ReadFile(".mcp.json"); string(raw) != "{}\n" {
		t.Fatalf(".mcp.json was changed: %q", raw)
	}
	if names := entries(t, dir); len(names) != 2 {
		t.Fatalf("written: %v", names)
	}
}

func TestGuestSetupSendsExactlyOneOpenConnectionToTheConnectRouteWithNoActorAndNoAuthorization(t *testing.T) {
	id := identity.Identity{Sub: guestSub}
	withIdentity(t, id, nil)
	host := newFakeHost(t, 201, `{"connectionId":"c","token":"t"}`)
	if _, _, stderr, err := setupAsGuest(t, host.origin, nil); err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	if host.calls() != 1 {
		t.Fatalf("the host was called %d times", host.calls())
	}
	r := host.requests[0]
	if r.Method != "POST" || r.URL.Path != "/connect" || r.URL.RawQuery != "" || r.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("%s %s?%s %q", r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Content-Type"))
	}
	for name := range r.Header {
		if strings.HasPrefix(strings.ToLower(name), "x-flmnt-actor") || strings.EqualFold(name, "Authorization") {
			t.Fatalf("sent the header %s", name)
		}
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(host.bodies[0]), &body); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"code": guestCode, "sub": guestSub, "clientId": id.ClientID("claude-code")}
	if !reflect.DeepEqual(body, want) {
		t.Fatalf("body %v, want %v", body, want)
	}
}

func TestGuestSetupWritesTheHostsEntryWithTheCredentialAt0600KeepingEveryOtherFileAndEntry(t *testing.T) {
	withIdentity(t, identity.Identity{Sub: guestSub}, nil)
	host := newFakeHost(t, 201, `{"connectionId":"7a8b9c0d-1e2f-4a3b-8c4d-5e6f7a8b9c0d","token":"ZmllbGRub3Rlcy10b2tlbg"}`)
	const own = `{"type":"http","url":"http://127.0.0.1:8000/h/own/mcp?client=claude-code"}`
	const other = `{"command":"x","args":["y"]}`
	dir, _, stderr, err := setupAsGuest(t, host.origin, func(dir string) {
		_ = os.WriteFile(".mcp.json", []byte(`{"mcpServers":{"flmnt":`+own+`,"other":`+other+`}}`), 0o644)
		_ = os.MkdirAll(".claude", 0o755)
		_ = os.WriteFile(".claude/settings.local.json", []byte(`{"permissions":{"allow":["Bash(ls)"]},"hooks":{"Stop":[]}}`), 0o644)
	})
	if err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	st, err := os.Stat(".mcp.json")
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf(".mcp.json mode: %v %v", st, err)
	}
	var mcp struct {
		MCPServers map[string]json.RawMessage `json:"mcpServers"`
	}
	raw, _ := os.ReadFile(".mcp.json")
	if err := json.Unmarshal(raw, &mcp); err != nil {
		t.Fatal(err)
	}
	if len(mcp.MCPServers) != 3 {
		t.Fatalf("servers: %s", raw)
	}
	var entry map[string]string
	_ = json.Unmarshal(mcp.MCPServers["flmnt-127-0-0-1"], &entry)
	if !reflect.DeepEqual(entry, map[string]string{"type": "http", "url": host.origin + "/c/ZmllbGRub3Rlcy10b2tlbg/mcp"}) {
		t.Fatalf("entry: %v in %s", entry, raw)
	}
	for name, want := range map[string]string{"flmnt": own, "other": other} {
		var a, b any
		_ = json.Unmarshal(mcp.MCPServers[name], &a)
		_ = json.Unmarshal([]byte(want), &b)
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("%s changed: %s", name, mcp.MCPServers[name])
		}
	}
	var settings map[string]any
	sraw, _ := os.ReadFile(".claude/settings.local.json")
	_ = json.Unmarshal(sraw, &settings)
	want := map[string]any{"permissions": map[string]any{"allow": []any{"Bash(ls)", "mcp__flmnt-127-0-0-1__*"}}, "hooks": map[string]any{"Stop": []any{}}}
	if !reflect.DeepEqual(settings, want) {
		t.Fatalf("settings: %s", sraw)
	}
	if names := entries(t, dir); !reflect.DeepEqual(names, []string{".claude", ".mcp.json"}) {
		t.Fatalf("files: %v", names)
	}
	if names := entries(t, dir+"/.claude"); !reflect.DeepEqual(names, []string{"settings.local.json"}) {
		t.Fatalf(".claude: %v", names)
	}
}

func TestAGuestSetupRerunReplacesTheEntrysCredentialAndKeepsOneEntry(t *testing.T) {
	withIdentity(t, identity.Identity{Sub: guestSub}, nil)
	host := newFakeHost(t, 201, `{"connectionId":"c2","token":"second"}`)
	_, _, stderr, err := setupAsGuest(t, host.origin, func(dir string) {
		_ = os.WriteFile(".mcp.json", []byte(`{"mcpServers":{"flmnt-127-0-0-1":{"type":"http","url":"`+host.origin+`/c/first/mcp"}}}`), 0o600)
	})
	if err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	raw, _ := os.ReadFile(".mcp.json")
	var mcp struct {
		MCPServers map[string]map[string]string `json:"mcpServers"`
	}
	_ = json.Unmarshal(raw, &mcp)
	if len(mcp.MCPServers) != 1 || mcp.MCPServers["flmnt-127-0-0-1"]["url"] != host.origin+"/c/second/mcp" {
		t.Fatalf("%s", raw)
	}
}

func TestAGuestSetupRefusalPrintsItsCodeDetailAndRemedyExitsNonZeroAndLeavesMCPJSONUnchanged(t *testing.T) {
	withIdentity(t, identity.Identity{Sub: guestSub}, nil)
	for code, status := range map[string]int{"TUNNEL_NOT_DECLARED": 403, "INVITE_CODE_INVALID": 403, "LOCAL_IDENTITY_REQUIRED": 422, "ACTOR_NOT_ACCEPTED": 403} {
		// FLMNT-ADR-003 §1's body as the host url answers it (contracts/adrs/refusal.schema.json): its sentence, not the
		// GraphQL extensions' detail
		body := `{"code":"` + code + `","sentence":"the detail of ` + code + `","remedy":"the remedy of ` + code + `","status":` + strconv.Itoa(status) + `,"context":"Provenance","details":{}}`
		host := newFakeHost(t, status, body)
		_, _, stderr, err := setupAsGuest(t, host.origin, func(dir string) {
			_ = os.WriteFile(".mcp.json", []byte("{}\n"), 0o644)
		})
		if !errors.Is(err, errReported) || stderr != code+": the detail of "+code+"\nremedy: the remedy of "+code+"\n" {
			t.Fatalf("%s: %v: %q", code, err, stderr)
		}
		if raw, _ := os.ReadFile(".mcp.json"); string(raw) != "{}\n" {
			t.Fatalf("%s: .mcp.json changed: %q", code, raw)
		}
		if _, err := os.Stat(".claude"); err == nil {
			t.Fatalf("%s: .claude was written", code)
		}
	}
}

func assertGuestWroteNothing(t *testing.T, dir string) {
	t.Helper()
	if raw, _ := os.ReadFile(".mcp.json"); string(raw) != "{}\n" {
		t.Fatalf(".mcp.json changed: %q", raw)
	}
	if names := entries(t, dir); len(names) != 1 {
		t.Fatalf("written: %v", names)
	}
}

func keepAnEmptyMCPJSON(dir string) { _ = os.WriteFile(".mcp.json", []byte("{}\n"), 0o644) }

func TestAGuestSetupAnswered503SaysItCanBeRetriedExitsNonZeroAndWritesNothing(t *testing.T) {
	withIdentity(t, identity.Identity{Sub: guestSub}, nil)
	host := newFakeHost(t, 503, `{"error":"The router did not answer, so no connection was opened.","retryable":true}`)
	dir, _, stderr, err := setupAsGuest(t, host.origin, keepAnEmptyMCPJSON)
	if !errors.Is(err, errReported) || !strings.Contains(stderr, "The router did not answer") || !strings.Contains(stderr, "try again") {
		t.Fatalf("%v: %q", err, stderr)
	}
	assertGuestWroteNothing(t, dir)
}

func TestAGuestSetupAnswered400SaysTheCLISentAMalformedRequestExitsNonZeroAndWritesNothing(t *testing.T) {
	withIdentity(t, identity.Identity{Sub: guestSub}, nil)
	host := newFakeHost(t, 400, `{"error":"the body names a field the route does not take: workspace","retryable":false}`)
	dir, _, stderr, err := setupAsGuest(t, host.origin, keepAnEmptyMCPJSON)
	if !errors.Is(err, errReported) || !strings.Contains(stderr, "malformed") || !strings.Contains(stderr, "the body names a field the route does not take: workspace") {
		t.Fatalf("%v: %q", err, stderr)
	}
	assertGuestWroteNothing(t, dir)
}

func TestAGuestSetupAnsweredOtherwiseThanByTheRouteSaysTheHostServesNoGuestConnectRouteAndWritesNothing(t *testing.T) {
	withIdentity(t, identity.Identity{Sub: guestSub}, nil)
	for _, answer := range []struct {
		status int
		body   string
	}{{404, "404 page not found"}, {200, "<html>a tunnel's page</html>"}, {201, `{"connectionId":"c"}`}, {500, `{}`}} {
		host := newFakeHost(t, answer.status, answer.body)
		dir, _, stderr, err := setupAsGuest(t, host.origin, keepAnEmptyMCPJSON)
		if !errors.Is(err, errReported) || !strings.Contains(stderr, "serves no guest connect route") {
			t.Fatalf("%d %s: %v: %q", answer.status, answer.body, err, stderr)
		}
		assertGuestWroteNothing(t, dir)
	}
}

func TestAGuestSetupThatReachesNothingSaysItsOwnNetworkErrorNamingTheOriginAndWritesNothing(t *testing.T) {
	withIdentity(t, identity.Identity{Sub: guestSub}, nil)
	gone := httptest.NewServer(http.NotFoundHandler())
	origin := gone.URL
	gone.Close()
	dir, _, stderr, err := setupAsGuest(t, origin, keepAnEmptyMCPJSON)
	if !errors.Is(err, errReported) || !strings.Contains(stderr, origin+" did not answer") {
		t.Fatalf("%v: %q", err, stderr)
	}
	assertGuestWroteNothing(t, dir)
}

func TestAGuestSetupNamesTheEntryAndTheOriginAndNeverPrintsTheCodeTheTokenOrTheEntrysURL(t *testing.T) {
	withIdentity(t, identity.Identity{Sub: guestSub}, nil)
	host := newFakeHost(t, 201, `{"connectionId":"c","token":"ZmllbGRub3Rlcy10b2tlbg"}`)
	_, stdout, stderr, err := setupAsGuest(t, host.origin, nil)
	if err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	if !strings.Contains(stdout, "flmnt-127-0-0-1") || !strings.Contains(stdout, host.origin) {
		t.Fatalf("stdout names neither the entry nor the origin: %q", stdout)
	}
	for _, secret := range []string{guestCode, "ZmllbGRub3Rlcy10b2tlbg", host.origin + "/c/"} {
		if strings.Contains(stdout+stderr, secret) {
			t.Fatalf("printed %q: %q %q", secret, stdout, stderr)
		}
	}
}

func TestASetupWhoseURLMatchesNoRecordedHostIsTheHostsOwnSetupAsBefore(t *testing.T) {
	withIdentity(t, identity.Identity{Sub: guestSub}, nil)
	host := newFakeHost(t, 201, `{"connectionId":"c","token":"t"}`)
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())
	t.Setenv("FLMNT_GRAPHQL_ENDPOINT", "")
	t.Setenv("FLMNT_SERVER_URL", "")
	if err := connect.Record(connect.Host{ServerURL: host.origin, Code: guestCode}); err != nil {
		t.Fatal(err)
	}
	// the host's own setup opens Claude Code's per-tool host credential on this machine's door (MR-14)
	door, _ := fakeRouter(t, `{"data":{"openHostConnection":{"status":201,"connectionId":"c","token":"tool-credential"}}}`)
	stubHostToolClient(t, door)
	resetFlags(rootCmd)
	resetFlags(setupCmd)
	var out, errb bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&errb)
	rootCmd.SetArgs([]string{"setup", "--server-url", "http://127.0.0.1:1/mcp", "--project", "6f9619ff-8b86-4d11-b42d-00c04fc964ff"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("%v: %s", err, errb.String())
	}
	if host.calls() != 0 {
		t.Fatalf("the recorded host was called %d times", host.calls())
	}
	raw, _ := os.ReadFile(".mcp.json")
	var mcp struct {
		MCPServers map[string]map[string]string `json:"mcpServers"`
	}
	_ = json.Unmarshal(raw, &mcp)
	if len(mcp.MCPServers) != 1 || mcp.MCPServers["flmnt"]["url"] != "http://127.0.0.1:1/h/tool-credential/mcp?workspace=6f9619ff-8b86-4d11-b42d-00c04fc964ff" {
		t.Fatalf(".mcp.json: %s", raw)
	}
	if _, err := os.Stat(".flmnt.json"); err != nil {
		t.Fatalf("the host's setup wrote no .flmnt.json: %v", err)
	}
}
