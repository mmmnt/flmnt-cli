package harness

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mmmnt/flmnt-cli/v2/internal/setup"
)

// X1: absent, the folder is ~/.flmnt/exports, beside ~/.flmnt/volumes (bd77fa7c).
func TestExportsPathDefaultsToDotFlmntExports(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)

	got, err := ExportsPath(&setup.ProjectConfig{}, "/CHECKOUT")
	if err != nil || got != filepath.Join(tmp, ".flmnt", "exports") {
		t.Fatalf("ExportsPath = %q (%v)", got, err)
	}
}

// X1: a leading ~ is the home directory, a relative path is read against the directory holding .flmnt.json, and an
// absolute one stands.
func TestExportsPathReadsTheDeclaration(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	for decl, want := range map[string]string{
		"~/archives":       filepath.Join(tmp, "archives"),
		"archives":         filepath.Join("/CHECKOUT", "archives"),
		"./out/archives":   filepath.Join("/CHECKOUT", "out", "archives"),
		"/srv/flmnt/arch/": "/srv/flmnt/arch",
	} {
		got, err := ExportsPath(&setup.ProjectConfig{ExportsPath: decl}, "/CHECKOUT")
		if err != nil || got != want {
			t.Errorf("%s: ExportsPath = %q (%v), want %q", decl, got, err, want)
		}
	}
}

// X1: an absent folder is made at 0700 with a .gitignore reading `*` and `!.gitignore`.
func TestMakeExportsDirCreatesTheFolderAt0700WithItsGitignore(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".flmnt", "exports")
	if err := MakeExportsDir(dir); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir)
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("folder mode %v (%v), want 0700", info.Mode().Perm(), err)
	}
	body, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if err != nil || string(body) != "*\n!.gitignore\n" {
		t.Fatalf(".gitignore = %q (%v)", body, err)
	}
}

// X1: a declared folder that already exists keeps the person's mode, and its .gitignore is written once, never
// overwritten.
func TestMakeExportsDirKeepsAnExistingFolderAndNeverOverwritesItsGitignore(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := MakeExportsDir(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := MakeExportsDir(dir); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(dir)
	if info.Mode().Perm() != 0o750 {
		t.Fatalf("folder mode %v, want the person's 0750 kept", info.Mode().Perm())
	}
	if body, _ := os.ReadFile(filepath.Join(dir, ".gitignore")); string(body) != "mine\n" {
		t.Fatalf(".gitignore overwritten: %q", body)
	}
}

func TestMakeExportsDirRefusesAFileInTheFoldersPlace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "exports")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := MakeExportsDir(path); err == nil {
		t.Fatal("a file in the folder's place was accepted")
	}
}
