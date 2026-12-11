package cmd

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mmmnt/flmnt-cli/v2/internal/connect"
	"github.com/mmmnt/flmnt-cli/v2/internal/identity"
)

func withIdentity(t *testing.T, id identity.Identity, err error) {
	t.Helper()
	orig := identityLoad
	identityLoad = func() (identity.Identity, error) { return id, err }
	t.Cleanup(func() { identityLoad = orig })
}

func hostThatCountsCalls(t *testing.T) (string, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	t.Cleanup(srv.Close)
	return srv.URL + "/mcp", &calls
}

func TestConnectWithNoLocalIdentityIsRefusedBeforeAnyNetworkCall(t *testing.T) {
	withIdentity(t, identity.Identity{}, errors.New("no local identity"))
	host, calls := hostThatCountsCalls(t)
	_, stderr, err := runDoorVerb(t, "", "connect", "--server-url", host, "--code", "QQBK4-9HFXD-Q9AA7-FWCSV")
	if !errors.Is(err, errReported) {
		t.Fatalf("expected a refusal, got %v", err)
	}
	if stderr != "LOCAL_IDENTITY_REQUIRED: this machine has no local identity to connect as\nremedy: run `flmnt login --local` first\n" {
		t.Fatalf("stderr: %q", stderr)
	}
	if calls.Load() != 0 {
		t.Fatalf("the host was called %d times", calls.Load())
	}
	if hosts, _ := connect.Load(); len(hosts) != 0 {
		t.Fatalf("a refused connect recorded %+v", hosts)
	}
}

func TestConnectRecordsTheHostAndTheCodeAt0600AndSendsNothing(t *testing.T) {
	withIdentity(t, identity.Identity{Sub: "local_5f1c9b2e-3d4a-4b6c-8e7f-9a0b1c2d3e4f"}, nil)
	host, calls := hostThatCountsCalls(t)
	out, stderr, err := runDoorVerb(t, "", "connect", "--server-url", host, "--code", "QQBK4-9HFXD-Q9AA7-FWCSV")
	if err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	if calls.Load() != 0 {
		t.Fatalf("connect made %d network calls", calls.Load())
	}
	hosts, _ := connect.Load()
	if len(hosts) != 1 || hosts[0].ServerURL != strings.TrimSuffix(host, "/mcp") || hosts[0].Code != "QQBK4-9HFXD-Q9AA7-FWCSV" {
		t.Fatalf("recorded %+v", hosts)
	}
	path, _ := connect.Path()
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("mode: %v %v", st, err)
	}
	if !strings.Contains(out, "nothing was sent") || !strings.Contains(out, "local_5f1c9b2e") {
		t.Fatalf("out: %q", out)
	}
}

func TestConnectNeedsBothTheURLAndTheCode(t *testing.T) {
	withIdentity(t, identity.Identity{Sub: "local_s"}, nil)
	_, stderr, err := runDoorVerb(t, "", "connect", "--server-url", "https://host.example/mcp")
	if !errors.Is(err, errReported) || !strings.Contains(stderr, "--code") {
		t.Fatalf("%v: %s", err, stderr)
	}
}

func TestConnectRecordsATrailingMcpOrSlashAsItsOrigin(t *testing.T) {
	withIdentity(t, identity.Identity{Sub: "local_5f1c9b2e-3d4a-4b6c-8e7f-9a0b1c2d3e4f"}, nil)
	_, stderr, err := runDoorVerb(t, "", "connect", "--server-url", "https://fieldnotes.tunnel.example/mcp/", "--code", "QQBK4-9HFXD-Q9AA7-FWCSV")
	if err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	hosts, _ := connect.Load()
	if len(hosts) != 1 || hosts[0].ServerURL != "https://fieldnotes.tunnel.example" {
		t.Fatalf("recorded %+v", hosts)
	}
}

func TestConnectRefusesAURLWithAnotherPathAQueryAFragmentOrUserinfoNamingThePart(t *testing.T) {
	withIdentity(t, identity.Identity{Sub: "local_5f1c9b2e-3d4a-4b6c-8e7f-9a0b1c2d3e4f"}, nil)
	for raw, part := range map[string]string{
		"https://fieldnotes.tunnel.example/other":  "path",
		"https://fieldnotes.tunnel.example/?a=b":   "query",
		"https://fieldnotes.tunnel.example/#top":   "fragment",
		"https://who:pw@fieldnotes.tunnel.example": "userinfo",
	} {
		_, stderr, err := runDoorVerb(t, "", "connect", "--server-url", raw, "--code", "QQBK4-9HFXD-Q9AA7-FWCSV")
		if !errors.Is(err, errReported) || !strings.Contains(stderr, part) {
			t.Fatalf("%s: %v: %q", raw, err, stderr)
		}
		if hosts, _ := connect.Load(); len(hosts) != 0 {
			t.Fatalf("%s: recorded %+v", raw, hosts)
		}
	}
}

func TestConnectRefusesHTTPToAHostThatIsNotLoopbackAndRecordsAnHTTPLoopbackURL(t *testing.T) {
	withIdentity(t, identity.Identity{Sub: "local_5f1c9b2e-3d4a-4b6c-8e7f-9a0b1c2d3e4f"}, nil)
	_, stderr, err := runDoorVerb(t, "", "connect", "--server-url", "http://fieldnotes.tunnel.example/mcp", "--code", "QQBK4-9HFXD-Q9AA7-FWCSV")
	if !errors.Is(err, errReported) || !strings.Contains(stderr, "https") {
		t.Fatalf("%v: %q", err, stderr)
	}
	if hosts, _ := connect.Load(); len(hosts) != 0 {
		t.Fatalf("recorded %+v", hosts)
	}
	_, stderr, err = runDoorVerb(t, "", "connect", "--server-url", "http://127.0.0.1:8000/mcp", "--code", "QQBK4-9HFXD-Q9AA7-FWCSV")
	if err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	if hosts, _ := connect.Load(); len(hosts) != 1 || hosts[0].ServerURL != "http://127.0.0.1:8000" {
		t.Fatalf("recorded %+v", hosts)
	}
}

func TestConnectsClosingLineNamesTheSetupStepAndSaysNothingWasSent(t *testing.T) {
	withIdentity(t, identity.Identity{Sub: "local_5f1c9b2e-3d4a-4b6c-8e7f-9a0b1c2d3e4f"}, nil)
	out, stderr, err := runDoorVerb(t, "", "connect", "--server-url", "https://fieldnotes.tunnel.example/mcp", "--code", "QQBK4-9HFXD-Q9AA7-FWCSV")
	if err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	last := lines[len(lines)-1]
	if !strings.Contains(last, "flmnt setup --server-url https://fieldnotes.tunnel.example") || !strings.Contains(last, "nothing was sent") {
		t.Fatalf("closing line: %q", last)
	}
	if strings.Contains(out, "QQBK4") {
		t.Fatalf("the code was printed: %q", out)
	}
}
