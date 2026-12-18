package cmd

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/mmmnt/flmnt-cli/v2/internal/identity"
)

// runHostSetupInRepo runs a host's `flmnt setup` against a loopback node in a fresh git repository, with ignore as its
// .gitignore (none when empty) and Claude Code's credential opened at a fake door.
func runHostSetupInRepo(t *testing.T, ignore string) string {
	t.Helper()
	endpoint, _ := fakeRouter(t, `{"data":{"openHostConnection":{"status":201,"connectionId":"c","token":"tool-credential"}}}`)
	dir := t.TempDir()
	t.Chdir(dir)
	if out, err := exec.Command("git", "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if ignore != "" {
		if err := os.WriteFile(".gitignore", []byte(ignore), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	stubHostToolClient(t, endpoint)
	resetFlags(rootCmd)
	var out, errb bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&errb)
	rootCmd.SetArgs([]string{"setup", "--server-url", "http://127.0.0.1:8000/mcp", "--project", "6f9619ff-8b86-4d11-b42d-00c04fc964ff"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("%v: %s", err, errb.String())
	}
	return out.String() + errb.String()
}

// v2.4.1: setup writes a credential into .mcp.json and leaves it untracked, but nothing stops a `git add .`. It does
// not edit the person's .gitignore; it says, in one line, that the file holds a credential and how to ignore it.
func TestHostSetupSaysOnceWhenNoIgnoreRuleCoversMCPJSON(t *testing.T) {
	said := runHostSetupInRepo(t, "")
	if strings.Count(said, ".mcp.json holds") != 1 || !strings.Contains(said, "add .mcp.json to .gitignore") {
		t.Fatalf("no single notice:\n%s", said)
	}
	if strings.Contains(said, "tool-credential") {
		t.Fatal("setup printed the credential")
	}
	if b, err := os.ReadFile(".gitignore"); err == nil || len(b) != 0 {
		t.Fatalf("setup wrote a .gitignore: %q", b)
	}
}

func TestHostSetupSaysNothingWhenAnIgnoreRuleCoversMCPJSON(t *testing.T) {
	if said := runHostSetupInRepo(t, ".mcp.json\n"); strings.Contains(said, ".mcp.json holds") {
		t.Fatalf("a notice with .mcp.json ignored:\n%s", said)
	}
}

// A guest's setup writes its connection's credential into .mcp.json too, and says the same.
func TestGuestSetupSaysOnceWhenNoIgnoreRuleCoversMCPJSON(t *testing.T) {
	withIdentity(t, identity.Identity{Sub: guestSub}, nil)
	host := newFakeHost(t, 201, `{"connectionId":"c","token":"t"}`)
	_, stdout, stderr, err := setupAsGuest(t, host.origin, func(string) {
		if out, err := exec.Command("git", "init", "-q").CombinedOutput(); err != nil {
			t.Fatalf("git init: %v %s", err, out)
		}
	})
	if err != nil || strings.Count(stdout, ".mcp.json holds") != 1 {
		t.Fatalf("%v: %q %q", err, stdout, stderr)
	}
}
