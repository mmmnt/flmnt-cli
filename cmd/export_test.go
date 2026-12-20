package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	exportRun     = "2c3d4e5f-6a7b-4c8d-9e0f-1a2b3c4d5e6f"
	exportStarted = `{"data":{"startExport":{"status":202,"run":"` + exportRun + `"}}}`
	exportAbsent  = "event: next\ndata: {\"data\":{\"exportResult\":{\"__typename\":\"Absence\",\"status\":\"not_found\",\"detail\":\"no export.started carries that run\"}}}\n\nevent: complete\n\n"
)

// exportEnded is exportResult's outcome (subgraph_snapshot_results.feat), its path inside core.
func exportEnded(name string) string {
	return "event: next\ndata: {\"data\":{\"exportResult\":{\"__typename\":\"ExportOutcome\",\"run\":\"" + exportRun + "\",\"path\":\"/var/lib/flmnt/exports/" + name + "\",\"workspaces\":[\"" + doorProjectID + "\"],\"streams\":[\"" + doorProjectID + "::domain\"],\"revisions\":[2],\"at\":\"2026-12-14T10:00:04.000Z\"}}}\n\nevent: complete\n\n"
}

// declares as its exports_path, and answers it.
func nodeBindsTheDeclaredFolder(t *testing.T) string {
	t.Helper()
	folder := t.TempDir()
	stubNodeExports(t, folder)
	declaredFolder = folder
	t.Cleanup(func() { declaredFolder = "" })
	return folder
}

// declaredFolder, when set, is the exports_path runArchiveVerb's checkout declares.
var declaredFolder string

// runArchiveVerb is runDoorVerb in a checkout whose .flmnt.json declares declaredFolder, when set.
func runArchiveVerb(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	return runDoorVerbWith(t, func(dir string) {
		if declaredFolder != "" {
			writeFile(t, filepath.Join(dir, ".flmnt.json"), `{"project_id":"`+doorProjectID+`","exports_path":"`+declaredFolder+`"}`)
		}
	}, "", args...)
}

// coreWrites stands in for core writing an archive into the folder at 0600 (XP-3).
func coreWrites(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("archive"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func mode(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}

/*
Rank 206 (EXT-05, audit P-3; XP-1 (a)): `flmnt export <bare name>` sends startExport with that name and no workspace
(every live one), prints the run id, waits on exportResult and prints the archive's host path: the node's folder joined
with the outcome's base name (X5). The archive stays in the folder.
*/
func TestExportOfABareNamePrintsTheArchivesHostPath(t *testing.T) {
	folder := nodeBindsTheDeclaredFolder(t)
	coreWrites(t, filepath.Join(folder, "field-notes.flmnt"))
	endpoint, got := fakeRouter(t, exportStarted, exportEnded("field-notes.flmnt"))
	out, stderr, err := runArchiveVerb(t, "export", "field-notes.flmnt", "--graphql-endpoint", endpoint)
	if err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	want := "Export started: run " + exportRun + "\n" +
		"Export finished: " + filepath.Join(folder, "field-notes.flmnt") + " (1 workspace(s), 2026-12-14T10:00:04.000Z)\n"
	if out != want || stderr != "" {
		t.Fatalf("out %q, stderr %q", out, stderr)
	}
	if len(*got) != 2 || !strings.Contains((*got)[0].Query, "startExport") || (*got)[0].Variables["p"] != "field-notes.flmnt" || (*got)[0].Variables["w"] != nil {
		t.Fatalf("sent %+v", *got)
	}
	if !strings.Contains((*got)[1].Query, "exportResult") || (*got)[1].Variables["r"] != exportRun {
		t.Fatalf("subscribed %+v", (*got)[1])
	}
}

// --workspace is sent as given, a name or an id; startExport resolves it (subgraph_snapshot_runs.feat).
func TestExportSendsTheWorkspaceAsGiven(t *testing.T) {
	folder := nodeBindsTheDeclaredFolder(t)
	coreWrites(t, filepath.Join(folder, "ledger.flmnt"))
	endpoint, got := fakeRouter(t, exportStarted, exportEnded("ledger.flmnt"))
	if _, stderr, err := runArchiveVerb(t, "export", "ledger.flmnt", "--workspace", "lab book", "--graphql-endpoint", endpoint); err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	if (*got)[0].Variables["w"] != "lab book" {
		t.Fatalf("sent %+v", (*got)[0])
	}
}

// XP-1 (a): any other path exports under its base name, then the archive is moved there at 0600 and its copy in the
// folder removed; the path printed is <path>.
func TestExportToAnotherPathMovesTheArchiveThereAt0600(t *testing.T) {
	folder := nodeBindsTheDeclaredFolder(t)
	coreWrites(t, filepath.Join(folder, "notes.flmnt"))
	dest := filepath.Join(t.TempDir(), "notes.flmnt")
	endpoint, got := fakeRouter(t, exportStarted, exportEnded("notes.flmnt"))
	out, stderr, err := runArchiveVerb(t, "export", dest, "--graphql-endpoint", endpoint)
	if err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	if (*got)[0].Variables["p"] != "notes.flmnt" {
		t.Fatalf("sent %+v; the door takes a bare name", (*got)[0])
	}
	if !strings.HasSuffix(out, "Export finished: "+dest+" (1 workspace(s), 2026-12-14T10:00:04.000Z)\n") {
		t.Fatalf("out %q", out)
	}
	if body, err := os.ReadFile(dest); err != nil || string(body) != "archive" || mode(t, dest) != 0o600 {
		t.Fatalf("moved archive %q (%v), mode %v", body, err, mode(t, dest))
	}
	if _, err := os.Stat(filepath.Join(folder, "notes.flmnt")); !os.IsNotExist(err) {
		t.Fatalf("the folder's copy was left: %v", err)
	}
}

// A <path> that already exists is refused before anything is sent: an export never overwrites a file.
func TestExportRefusesAnExistingPathAndSendsNothing(t *testing.T) {
	nodeBindsTheDeclaredFolder(t)
	dest := filepath.Join(t.TempDir(), "notes.flmnt")
	coreWrites(t, dest)
	endpoint, got := fakeRouter(t, exportStarted)
	_, stderr, err := runArchiveVerb(t, "export", dest, "--graphql-endpoint", endpoint)
	if ExitCode(err) != 1 || !strings.Contains(stderr, dest+" already exists") || len(*got) != 0 {
		t.Fatalf("exit %d, stderr %q, sent %d", ExitCode(err), stderr, len(*got))
	}
}

// Each refusal passes through on stderr with its code, exits 1, and nothing is waited on; the name that is not bare
// is the door's 400.
func TestExportPassesEachRefusalThrough(t *testing.T) {
	nodeBindsTheDeclaredFolder(t)
	for _, code := range []string{"SNAPSHOT_WRITE_FAILED", "SNAPSHOT_EMPTY", "RUN_OPEN", "WRITES_PAUSED", "WORKSPACE_NOT_FOUND", "BAD_REQUEST"} {
		endpoint, got := fakeRouter(t, refusal(code))
		out, stderr, err := runArchiveVerb(t, "export", "..", "--graphql-endpoint", endpoint)
		if ExitCode(err) != 1 || out != "" || !strings.HasPrefix(stderr, code+": refused "+code) || len(*got) != 1 {
			t.Fatalf("%s: exit %d, out %q, stderr %q, sent %d", code, ExitCode(err), out, stderr, len(*got))
		}
	}
}

// The Absence is printed and exits 1, never an outcome.
func TestExportsAbsenceExitsOne(t *testing.T) {
	nodeBindsTheDeclaredFolder(t)
	endpoint, _ := fakeRouter(t, exportStarted, exportAbsent)
	out, stderr, err := runArchiveVerb(t, "export", "x.flmnt", "--graphql-endpoint", endpoint)
	if ExitCode(err) != 1 || !strings.Contains(stderr, "no export.started carries that run") || strings.Contains(out, "finished") {
		t.Fatalf("exit %d, out %q, stderr %q", ExitCode(err), out, stderr)
	}
}

// Ctrl-C after the run id leaves the export going, says where the archive lands and that it is not moved, sends
// nothing more and exits 130.
func TestExportInterruptedLeavesTheRunGoingAndExits130(t *testing.T) {
	folder := nodeBindsTheDeclaredFolder(t)
	dest := filepath.Join(t.TempDir(), "notes.flmnt")
	endpoint, got := fakeRouter(t, exportStarted, sseHang)
	hung := make(chan struct{})
	sseHung[endpoint] = hung
	interruptAfter(t, hung)
	out, stderr, err := runArchiveVerb(t, "export", dest, "--graphql-endpoint", endpoint)
	if ExitCode(err) != 130 || out != "Export started: run "+exportRun+"\n" {
		t.Fatalf("exit %d, out %q (%v)", ExitCode(err), out, err)
	}
	for _, want := range []string{exportRun, filepath.Join(folder, "notes.flmnt"), "not moved to " + dest} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("stderr %q lacks %q", stderr, want)
		}
	}
	if len(*got) != 2 {
		t.Fatalf("sent %d operations; only the start and the subscription", len(*got))
	}
}

// With no running core binding an exports folder, nothing is sent.
func TestExportRefusesWhenNoNodeBindsAnExportsFolder(t *testing.T) {
	stubNodeExports(t, "")
	endpoint, got := fakeRouter(t, exportStarted)
	_, stderr, err := runArchiveVerb(t, "export", "x.flmnt", "--graphql-endpoint", endpoint)
	if ExitCode(err) != 1 || !strings.Contains(stderr, "no running node binds an exports folder") || len(*got) != 0 {
		t.Fatalf("exit %d, stderr %q, sent %d", ExitCode(err), stderr, len(*got))
	}
}

// XP-2 (a): the host path is the running core's folder, never this checkout's, and the difference is said.
func TestExportPrintsTheNodesFolderAndSaysWhenTheCheckoutDeclaresAnother(t *testing.T) {
	declared := nodeBindsTheDeclaredFolder(t)
	node := t.TempDir()
	stubNodeExports(t, node)
	coreWrites(t, filepath.Join(node, "x.flmnt"))
	endpoint, _ := fakeRouter(t, exportStarted, exportEnded("x.flmnt"))
	out, stderr, err := runArchiveVerb(t, "export", "x.flmnt", "--graphql-endpoint", endpoint)
	if err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	if !strings.Contains(out, "Export finished: "+filepath.Join(node, "x.flmnt")) ||
		stderr != "The node writes archives to "+node+"; this checkout declares "+declared+", which takes effect at the next `flmnt local up`.\n" {
		t.Fatalf("out %q, stderr %q", out, stderr)
	}
}
