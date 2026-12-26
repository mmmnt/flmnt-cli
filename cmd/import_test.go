package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const importStarted = `{"data":{"startImport":{"status":202,"run":"` + importRun + `"}}}`

const importRun = "3e7a1c2d-4b5e-4f60-8a71-9b2c3d4e5f60"

// importEnded is importResult's outcome, one workspace rebuilt with the given parity.
func importEnded(name, parity string) string {
	return "event: next\ndata: {\"data\":{\"importResult\":{\"__typename\":\"ImportOutcome\",\"run\":\"" + importRun + "\",\"path\":\"/var/lib/flmnt/exports/" + name + "\",\"workspaces\":[\"" + doorProjectID + "\"],\"entries\":1,\"rebuilt\":[{\"workspace\":\"" + doorProjectID + "\",\"replayed\":1,\"parity\":" + parity + "}],\"at\":\"2026-12-14T11:00:02.000Z\"}}}\n\nevent: complete\n\n"
}

// nodeBindsTheDeclaredFolder makes the running core bind a folder of the test's own, which runArchiveVerb's checkout
/*
`flmnt import <bare name> [--as <name>]` sends startImport with that name, prints the run id, waits on importResult and
prints what it loaded and each workspace's rebuild.
*/
func TestImportOfABareNamePrintsTheOutcome(t *testing.T) {
	folder := nodeBindsTheDeclaredFolder(t)
	endpoint, got := fakeRouter(t, importStarted, importEnded("ledger.flmnt", `{"ok":false,"differences":["graph: entry e1 missing"]}`))
	out, stderr, err := runArchiveVerb(t, "import", "ledger.flmnt", "--as", "ledger", "--graphql-endpoint", endpoint)
	if err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	want := "Import started: run " + importRun + "\n" +
		"Import finished: " + filepath.Join(folder, "ledger.flmnt") + ", 1 entries into 1 workspace(s) (2026-12-14T11:00:02.000Z)\n" +
		"  " + doorProjectID + ": replayed 1 entries, 1 parity difference(s)\n    - graph: entry e1 missing\n"
	if out != want {
		t.Fatalf("out %q", out)
	}
	if !strings.Contains((*got)[0].Query, "startImport") || (*got)[0].Variables["p"] != "ledger.flmnt" || (*got)[0].Variables["a"] != "ledger" {
		t.Fatalf("sent %+v", (*got)[0])
	}
	if !strings.Contains((*got)[1].Query, "importResult") || (*got)[1].Variables["r"] != importRun {
		t.Fatalf("subscribed %+v", (*got)[1])
	}
}

// XP-1 (a): any other path is copied into the folder at 0600 under its base name before the run starts, and the copy
// stays; --as absent is sent as null.
func TestImportOfAnotherPathCopiesItIntoTheFolderAt0600(t *testing.T) {
	folder := nodeBindsTheDeclaredFolder(t)
	src := filepath.Join(t.TempDir(), "ledger.flmnt")
	if err := os.WriteFile(src, []byte("archive"), 0o644); err != nil {
		t.Fatal(err)
	}
	endpoint, got := fakeRouter(t, importStarted, importEnded("ledger.flmnt", `{"ok":true,"differences":[]}`))
	out, stderr, err := runArchiveVerb(t, "import", src, "--graphql-endpoint", endpoint)
	if err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	copied := filepath.Join(folder, "ledger.flmnt")
	if body, err := os.ReadFile(copied); err != nil || string(body) != "archive" || mode(t, copied) != 0o600 {
		t.Fatalf("copy %q (%v), mode %v", body, err, mode(t, copied))
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatalf("the source was moved: %v", err)
	}
	if (*got)[0].Variables["p"] != "ledger.flmnt" || (*got)[0].Variables["a"] != nil {
		t.Fatalf("sent %+v", (*got)[0])
	}
	if !strings.HasSuffix(out, "  "+doorProjectID+": replayed 1 entries, parity ok\n") {
		t.Fatalf("out %q", out)
	}
}

// XP-1 (a): the copy is refused when the folder already holds that name; nothing is sent and the file there is kept.
func TestImportRefusesACopyWhenTheNameIsTakenAndSendsNothing(t *testing.T) {
	folder := nodeBindsTheDeclaredFolder(t)
	coreWrites(t, filepath.Join(folder, "ledger.flmnt"))
	src := filepath.Join(t.TempDir(), "ledger.flmnt")
	if err := os.WriteFile(src, []byte("another"), 0o600); err != nil {
		t.Fatal(err)
	}
	endpoint, got := fakeRouter(t, importStarted)
	_, stderr, err := runArchiveVerb(t, "import", src, "--graphql-endpoint", endpoint)
	if ExitCode(err) != 1 || !strings.Contains(stderr, "already holds "+filepath.Join(folder, "ledger.flmnt")) || len(*got) != 0 {
		t.Fatalf("exit %d, stderr %q, sent %d", ExitCode(err), stderr, len(*got))
	}
	if body, _ := os.ReadFile(filepath.Join(folder, "ledger.flmnt")); string(body) != "archive" {
		t.Fatalf("the folder's file was overwritten: %q", body)
	}
}

func TestImportPassesEachRefusalThrough(t *testing.T) {
	nodeBindsTheDeclaredFolder(t)
	for _, code := range []string{"WORKSPACE_EXISTS", "RUN_OPEN", "WRITES_PAUSED", "IMPORT_AS_SINGLE_WORKSPACE", "BAD_REQUEST"} {
		endpoint, got := fakeRouter(t, refusal(code))
		out, stderr, err := runArchiveVerb(t, "import", "ledger.flmnt", "--graphql-endpoint", endpoint)
		if ExitCode(err) != 1 || out != "" || !strings.HasPrefix(stderr, code+": refused "+code) || len(*got) != 1 {
			t.Fatalf("%s: exit %d, out %q, stderr %q, sent %d", code, ExitCode(err), out, stderr, len(*got))
		}
	}
}

func TestImportInterruptedLeavesTheRunGoingAndExits130(t *testing.T) {
	folder := nodeBindsTheDeclaredFolder(t)
	endpoint, got := fakeRouter(t, importStarted, sseHang)
	hung := make(chan struct{})
	sseHung[endpoint] = hung
	interruptAfter(t, hung)
	out, stderr, err := runArchiveVerb(t, "import", "ledger.flmnt", "--graphql-endpoint", endpoint)
	if ExitCode(err) != 130 || out != "Import started: run "+importRun+"\n" {
		t.Fatalf("exit %d, out %q (%v)", ExitCode(err), out, err)
	}
	if !strings.Contains(stderr, importRun) || !strings.Contains(stderr, filepath.Join(folder, "ledger.flmnt")) || len(*got) != 2 {
		t.Fatalf("stderr %q, sent %d", stderr, len(*got))
	}
}
