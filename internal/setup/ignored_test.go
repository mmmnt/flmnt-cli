package setup

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func gitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	return dir
}

// v2.4.1: setup leaves .mcp.json untracked but not ignored. It does not edit the person's ignore files; it tells them,
// so it reports whether any ignore rule covers .mcp.json: .gitignore, .git/info/exclude, or none. Outside a repository
// there is nothing to commit it into.
func TestMCPJSONUnignoredIsTrueOnlyInARepositoryWithNoRuleCoveringIt(t *testing.T) {
	bare := gitRepo(t)
	if !MCPJSONUnignored(bare) {
		t.Fatal("a repository with no ignore rule reads as ignoring .mcp.json")
	}
	ignored := gitRepo(t)
	if err := os.WriteFile(filepath.Join(ignored, ".gitignore"), []byte(".mcp.json\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if MCPJSONUnignored(ignored) {
		t.Fatal(".gitignore's rule was not seen")
	}
	excluded := gitRepo(t)
	if err := os.WriteFile(filepath.Join(excluded, ".git", "info", "exclude"), []byte(".mcp.json\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if MCPJSONUnignored(excluded) {
		t.Fatal(".git/info/exclude's rule was not seen")
	}
	if MCPJSONUnignored(t.TempDir()) {
		t.Fatal("a folder outside any repository reads as unignored")
	}
}
