package cmd

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
)

const corpusTestWorkspace = "6f9619ff-8b86-4d11-b42d-00c04fc964ff"

// corpusDoor serves one DOC-NODE entry for any memorySlice, so a render has one document to write.
func corpusDoor(t *testing.T) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"memorySlice":[{"id":"doc-1","causationId":"doc-1","entryType":"decision.made","timestamp":"2026-12-17T00:00:00.000Z","content":"DOC-NODE · THE METHODOLOGY v4.1 (page 1) — the stack."}]}}`))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("FILAMENT_GRAPHQL_ENDPOINT", srv.URL+"/graphql")
}

// runCorpusIn runs `flmnt corpus` for corpusTestWorkspace from a fresh working directory under a fresh HOME, and
// returns both directories.
func runCorpusIn(t *testing.T, set func(*cobra.Command)) (home, cwd string) {
	t.Helper()
	home, cwd = t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(cwd)
	corpusDoor(t)
	c := corpusTestCmd()
	for name, value := range map[string]string{"server-url": "http://127.0.0.1:8000/mcp", "project": corpusTestWorkspace} {
		if err := c.Flags().Set(name, value); err != nil {
			t.Fatal(err)
		}
	}
	if set != nil {
		set(c)
	}
	if err := runCorpus(c, nil); err != nil {
		t.Fatalf("corpus: %v", err)
	}
	return home, cwd
}

/*
G-1 (ac216ce8, under bd77fa7c "anything flmnt generates is scoped to ~/.flmnt/"): with no --out the documents go to

	~/.flmnt/corpus/<workspace>, the folder made at 0700, and nothing is written in the working directory.
*/
func TestCorpusWithNoOutWritesUnderTheHomeCorpusFolderOfTheWorkspace(t *testing.T) {
	home, cwd := runCorpusIn(t, nil)

	dir := filepath.Join(home, ".flmnt", "corpus", corpusTestWorkspace)
	if got := entries(t, dir); len(got) == 0 {
		t.Fatalf("nothing written in %s", dir)
	}
	if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("%s: %v %v, want mode 0700", dir, fi, err)
	}
	if got := entries(t, cwd); len(got) != 0 {
		t.Fatalf("the working directory gained %v", got)
	}
}

/* --out is unchanged and still wins. */
func TestCorpusOutStillWins(t *testing.T) {
	var out string
	home, _ := runCorpusIn(t, func(c *cobra.Command) {
		out = filepath.Join(t.TempDir(), "training")
		_ = c.Flags().Set("out", out)
	})

	if got := entries(t, out); len(got) == 0 {
		t.Fatalf("nothing written in --out %s", out)
	}
	if _, err := os.Stat(filepath.Join(home, ".flmnt", "corpus")); !os.IsNotExist(err) {
		t.Fatalf("~/.flmnt/corpus was made although --out was given: %v", err)
	}
}

/* --hook, the SessionStart refresh, writes to the same default. */
func TestCorpusHookWritesToTheSameDefault(t *testing.T) {
	home, cwd := runCorpusIn(t, func(c *cobra.Command) { _ = c.Flags().Set("hook", "true") })

	if got := entries(t, filepath.Join(home, ".flmnt", "corpus", corpusTestWorkspace)); len(got) == 0 {
		t.Fatal("the hook wrote nothing under ~/.flmnt/corpus/<workspace>")
	}
	if got := entries(t, cwd); len(got) != 0 {
		t.Fatalf("the working directory gained %v", got)
	}
}

/* A workspace that cannot name one folder (a name with a separator, or a dot path) is refused before anything is written. */
func TestCorpusRefusesAWorkspaceThatCannotNameOneFolder(t *testing.T) {
	for _, project := range []string{"../escape", "a/b", ".."} {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Chdir(t.TempDir())
		corpusDoor(t)
		c := corpusTestCmd()
		_ = c.Flags().Set("server-url", "http://127.0.0.1:8000/mcp")
		_ = c.Flags().Set("project", project)
		if err := runCorpus(c, nil); err == nil {
			t.Errorf("%q: want a refusal", project)
		}
		if _, err := os.Stat(filepath.Join(home, ".flmnt")); !os.IsNotExist(err) {
			t.Errorf("%q: ~/.flmnt was written to: %v", project, err)
		}
	}
}
