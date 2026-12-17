package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// kitScripts is every hook script the kit embeds, read from the catalog itself.
func kitScripts(t *testing.T) []string {
	t.Helper()
	entries, err := assets.ReadDir("assets/hooks")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

/*
G-2 (flmnt decision ac216ce8, under bd77fa7c): setup writes its hook scripts once per machine to ~/.flmnt/hooks/, the

	folder 0700 and each script 0755, and writes none into the checkout.
*/
func TestRunWritesTheHookScriptsUnderTheHomeHooksFolderAndNoneInTheCheckout(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	if err := Run(Config{ServerURL: "u", ProjectID: "p", Dir: dir}); err != nil {
		t.Fatal(err)
	}
	hooks := filepath.Join(home, ".flmnt", "hooks")
	fi, err := os.Stat(hooks)
	if err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("%s: %v %v, want a folder at 0700", hooks, fi, err)
	}
	for _, name := range kitScripts(t) {
		fi, err := os.Stat(filepath.Join(hooks, name))
		if err != nil || fi.Mode().Perm() != 0o755 {
			t.Fatalf("%s: %v %v, want 0755", name, fi, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".claude", "flmnt-hooks")); !os.IsNotExist(err) {
		t.Fatalf("the checkout gained .claude/flmnt-hooks: %v", err)
	}
}

/* .claude/settings.local.json names each script by its absolute path under ~/.flmnt/hooks. */
func TestRunNamesEachHookScriptByItsAbsolutePath(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	if err := Run(Config{ServerURL: "u", ProjectID: "p", Dir: dir}); err != nil {
		t.Fatal(err)
	}
	hooks := filepath.Join(home, ".flmnt", "hooks")
	ups := hookCommands(t, dir, "UserPromptSubmit")
	pre := hookCommands(t, dir, "PreToolUse")
	compact := hookCommands(t, dir, "PreCompact")
	for _, want := range []struct {
		got  []string
		name string
	}{{ups, "mistake-capture-reminder.sh"}, {ups, "plan-detection.sh"}, {ups, "supersession-detect.sh"}, {ups, "mcp-search-reminder.sh"}, {pre, "causal-ref-gate.sh"}, {compact, "precompact-checkpoint.sh"}} {
		if count(want.got, `"`+filepath.Join(hooks, want.name)+`"`) != 1 {
			t.Fatalf("%s not named by its absolute path in %v", want.name, want.got)
		}
	}
	b, _ := os.ReadFile(filepath.Join(dir, ".claude", "settings.local.json"))
	if strings.Contains(string(b), "CLAUDE_PROJECT_DIR") || strings.Contains(string(b), "flmnt-hooks") {
		t.Fatalf("settings still name the checkout's scripts:\n%s", b)
	}
}

/*
A checkout set up before G-2 loses only setup's own files from .claude/flmnt-hooks/ (recognised by the embedded

	scripts' names); any other file stays, and so does the folder that holds it.
*/
func TestRunRemovesOnlyItsOwnOldScriptsFromTheCheckout(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	old := filepath.Join(dir, ".claude", "flmnt-hooks")
	if err := os.MkdirAll(old, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range append(kitScripts(t), "mine.sh") {
		if err := os.WriteFile(filepath.Join(old, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := Run(Config{ServerURL: "u", ProjectID: "p", Dir: dir}); err != nil {
		t.Fatal(err)
	}
	left, err := os.ReadDir(old)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 1 || left[0].Name() != "mine.sh" {
		t.Fatalf(".claude/flmnt-hooks holds %v, want only mine.sh", left)
	}
}

/* A folder left empty once setup's own scripts are gone is removed with them. */
func TestRunRemovesTheOldScriptsFolderOnceItIsEmpty(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	old := filepath.Join(dir, ".claude", "flmnt-hooks")
	if err := os.MkdirAll(old, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range kitScripts(t) {
		if err := os.WriteFile(filepath.Join(old, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := Run(Config{ServerURL: "u", ProjectID: "p", Dir: dir}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf(".claude/flmnt-hooks is still there: %v", err)
	}
}

/* The hooks an earlier setup wrote by $CLAUDE_PROJECT_DIR are replaced by the absolute ones, not kept beside them. */
func TestRunReplacesTheCheckoutRelativeHooksAnEarlierSetupWrote(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	seedSettings(t, dir, `{"hooks":{"PreToolUse":[{"matcher":"mcp__flmnt__record_decision","hooks":[{"type":"command","command":"\"$CLAUDE_PROJECT_DIR/.claude/flmnt-hooks/causal-ref-gate.sh\""}]}]}}`)
	if err := Run(Config{ServerURL: "u", ProjectID: "p", Dir: dir}); err != nil {
		t.Fatal(err)
	}
	pre := hookCommands(t, dir, "PreToolUse")
	if len(pre) != 1 || pre[0] != `"`+filepath.Join(home, ".flmnt", "hooks", "causal-ref-gate.sh")+`"` {
		t.Fatalf("PreToolUse = %v", pre)
	}
}

func mustHookScriptsDir(t *testing.T) string {
	t.Helper()
	dir, err := HookScriptsDir()
	if err != nil {
		t.Fatal(err)
	}
	return dir
}
