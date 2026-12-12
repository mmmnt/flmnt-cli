package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/mmmnt/flmnt-cli/v2/internal/auth"
)

const (
	parityDiffers = `{"data":{"parityResult":{"__typename":"ParityResult","workspace":"6f9619ff-8b86-4d11-b42d-00c04fc964ff","parity":{"ok":false,"differences":["graph: entry e1 missing"]},"at":"2026-11-26T10:00:00Z"}}}`
	parityAbsent  = `{"data":{"parityResult":{"__typename":"Absence","status":"not_found","detail":"no rebuild of this workspace has finished"}}}`
	progressShown = `{"data":{"rebuildProgress":{"__typename":"RebuildProgress","workspace":"6f9619ff-8b86-4d11-b42d-00c04fc964ff","replayed":128,"at":"2026-11-26T10:00:00Z"}}}`
)

func TestLocalParityPrintsEachDifference(t *testing.T) {
	endpoint, got := fakeRouter(t, lookupLabBook, parityDiffers)
	out, stderr, err := runDoorVerb(t, "", "local", "parity", "--workspace", "lab book", "--graphql-endpoint", endpoint)
	if err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	want := "Parity of lab book: 1 difference(s) (rebuild finished 2026-11-26T10:00:00Z)\n  - graph: entry e1 missing\n"
	if out != want || (*got)[1].Variables["w"] != "6f9619ff-8b86-4d11-b42d-00c04fc964ff" {
		t.Fatalf("got %q", out)
	}
}

func TestAnAbsenceIsDataAndExitsZero(t *testing.T) {
	endpoint, _ := fakeRouter(t, lookupLabBook, parityAbsent)
	out, _, err := runDoorVerb(t, "", "local", "parity", "--workspace", "lab book", "--graphql-endpoint", endpoint)
	if err != nil || out != "No parity for lab book: no rebuild of this workspace has finished\n" {
		t.Fatalf("%v: %q", err, out)
	}
	endpoint, _ = fakeRouter(t, lookupLabBook, parityAbsent)
	out, _, err = runDoorVerb(t, "", "local", "parity", "--workspace", "lab book", "--json", "--graphql-endpoint", endpoint)
	var v map[string]any
	if err != nil || json.Unmarshal([]byte(out), &v) != nil || v["status"] != "not_found" || v["detail"] == "" {
		t.Fatalf("%v: %q", err, out)
	}
}

func TestLocalProgressPrintsTheReplayedCount(t *testing.T) {
	endpoint, _ := fakeRouter(t, lookupLabBook, progressShown)
	out, _, err := runDoorVerb(t, "", "local", "progress", "--workspace", "lab book", "--graphql-endpoint", endpoint)
	if err != nil || out != "The latest rebuild of lab book replayed 128 entries (finished 2026-11-26T10:00:00Z)\n" {
		t.Fatalf("%v: %q", err, out)
	}
}

// runWithCheckout runs a verb with HOME and the working directory already prepared by the test.
func runWithCheckout(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	resetFlags(rootCmd)
	var out, errb bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&errb)
	rootCmd.SetArgs(args)
	err := rootCmd.Execute()
	return out.String(), errb.String(), err
}

func TestTheDefaultWorkspaceIsTheCheckoutsProjectAndNeverTheActiveOne(t *testing.T) {
	endpoint, got := fakeRouter(t, progressShown)
	if _, stderr, err := runDoorVerb(t, "", "local", "progress", "--graphql-endpoint", endpoint); err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	if (*got)[0].Variables["w"] != doorProjectID {
		t.Fatalf("the checkout's project_id is the default: %+v", (*got)[0].Variables)
	}
	endpoint, got = fakeRouter(t, lookupLabBook, progressShown)
	_, stderr, err := runDoorVerbWith(t, func(dir string) {
		noCheckout(dir)
		_ = auth.SaveConfig(auth.CLIConfig{ActiveWorkspaceID: "6f9619ff-8b86-4d11-b42d-00c04fc964ff"})
	}, "", "local", "progress", "--graphql-endpoint", endpoint)
	if !errors.Is(err, errReported) || !strings.Contains(stderr, "no workspace named: pass --workspace <name or id>, or declare project_id in .flmnt.json\n") || len(*got) != 0 || len(*tokenSends[endpoint]) != 0 {
		t.Fatalf("the active workspace is no default (HA-2): %v: %s (%d sends)", err, stderr, len(*got))
	}
}

func TestWithNoWorkspaceAnywhereItIsRefusedBeforeAnyCall(t *testing.T) {
	endpoint, got := fakeRouter(t, lookupLabBook)
	_, stderr, err := runDoorVerbWith(t, noCheckout, "", "local", "parity", "--graphql-endpoint", endpoint)
	if !errors.Is(err, errReported) || !strings.Contains(stderr, "no workspace named") || len(*got) != 0 {
		t.Fatalf("%v: %s (%d sends)", err, stderr, len(*got))
	}
}
