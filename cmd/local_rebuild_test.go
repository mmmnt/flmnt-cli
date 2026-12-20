package cmd

import (
	"context"
	"strings"
	"testing"
)

const (
	rebuildRun     = "0f1e2d3c-4b5a-4c6d-8e7f-90a1b2c3d4e5"
	rebuildStarted = `{"data":{"startRebuild":{"status":202,"run":"` + rebuildRun + `"}}}`
	rebuildEnded   = "event: next\ndata: {\"data\":{\"rebuildResult\":{\"__typename\":\"RebuildOutcome\",\"run\":\"" + rebuildRun + "\",\"workspace\":\"" + doorProjectID + "\",\"replayed\":3,\"parity\":{\"ok\":true,\"differences\":[]},\"at\":\"2026-12-13T09:00:05.000Z\"}}}\n\nevent: complete\n\n"
	rebuildDiffers = "event: next\ndata: {\"data\":{\"rebuildResult\":{\"__typename\":\"RebuildOutcome\",\"run\":\"" + rebuildRun + "\",\"workspace\":\"" + doorProjectID + "\",\"replayed\":3,\"parity\":{\"ok\":false,\"differences\":[\"graph: entry e1 missing\"]},\"at\":\"2026-12-13T09:00:05.000Z\"}}}\n\nevent: complete\n\n"
	rebuildAbsent  = "event: next\ndata: {\"data\":{\"rebuildResult\":{\"__typename\":\"Absence\",\"status\":\"not_found\",\"detail\":\"no rebuild.started carries that run\"}}}\n\nevent: complete\n\n"
)

func refusal(code string) string {
	return `{"data":null,"errors":[{"message":"` + code + `","extensions":{"code":"` + code + `","detail":"refused ` + code + `","remedy":"","status":409,"context":"Lifecycle","details":{}}}]}`
}

/*
Rank 205 (EXT-05, audit P-2; PRD §6.2 Data): `flmnt local rebuild` sends startRebuild for the checkout's workspace, prints
the run id the 202 names, then waits on rebuildResult(run) and prints the outcome, its replayed count and its parity
(Q3 (a), 1f8fcc61: no --no-wait). An outcome exits 0.
*/
func TestLocalRebuildPrintsTheRunThenWaitsAndPrintsTheOutcome(t *testing.T) {
	endpoint, got := fakeRouter(t, rebuildStarted, rebuildEnded)
	out, stderr, err := runDoorVerb(t, "", "local", "rebuild", "--graphql-endpoint", endpoint)
	if err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	want := "Rebuild started: run " + rebuildRun + "\n" +
		"Rebuild of " + doorProjectID + " finished: replayed 3 entries, parity ok (2026-12-13T09:00:05.000Z)\n"
	if out != want {
		t.Fatalf("got %q", out)
	}
	if len(*got) != 2 || !strings.Contains((*got)[0].Query, "startRebuild") || (*got)[0].Variables["w"] != doorProjectID {
		t.Fatalf("sent %+v", *got)
	}
	if !strings.Contains((*got)[1].Query, "rebuildResult") || (*got)[1].Variables["r"] != rebuildRun {
		t.Fatalf("subscribed %+v", (*got)[1])
	}
}

// Parity's differences are printed one per line; an outcome still exits 0.
func TestLocalRebuildPrintsEachParityDifference(t *testing.T) {
	endpoint, _ := fakeRouter(t, rebuildStarted, rebuildDiffers)
	out, _, err := runDoorVerb(t, "", "local", "rebuild", "--graphql-endpoint", endpoint)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out, "finished: replayed 3 entries, 1 parity difference(s) (2026-12-13T09:00:05.000Z)\n  - graph: entry e1 missing\n") {
		t.Fatalf("got %q", out)
	}
}

// --workspace resolves a name through workspaceLookup (CD-8), and the run is started for the id it names.
func TestLocalRebuildResolvesAWorkspaceName(t *testing.T) {
	endpoint, got := fakeRouter(t, lookupLabBook, rebuildStarted, rebuildEnded)
	if _, stderr, err := runDoorVerb(t, "", "local", "rebuild", "--workspace", "lab book", "--graphql-endpoint", endpoint); err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	if (*got)[1].Variables["w"] != "6f9619ff-8b86-4d11-b42d-00c04fc964ff" {
		t.Fatalf("started %+v", (*got)[1])
	}
}

// Each refusal passes through on stderr with its code, exits 1, and nothing is waited on.
func TestLocalRebuildPassesEachRefusalThrough(t *testing.T) {
	for _, code := range []string{"RUN_OPEN", "WRITES_PAUSED", "WORKSPACE_NOT_FOUND"} {
		endpoint, got := fakeRouter(t, refusal(code))
		out, stderr, err := runDoorVerb(t, "", "local", "rebuild", "--graphql-endpoint", endpoint)
		if err == nil || ExitCode(err) != 1 || out != "" || !strings.HasPrefix(stderr, code+": refused "+code) {
			t.Fatalf("%s: exit %d, out %q, stderr %q", code, ExitCode(err), out, stderr)
		}
		if len(*got) != 1 {
			t.Fatalf("%s: sent %d operations after the refusal", code, len(*got)-1)
		}
	}
}

// The Absence is the answer for a run no rebuild.started carries: it is printed and exits 1, never an outcome.
func TestLocalRebuildsAbsenceExitsOne(t *testing.T) {
	endpoint, _ := fakeRouter(t, rebuildStarted, rebuildAbsent)
	out, stderr, err := runDoorVerb(t, "", "local", "rebuild", "--graphql-endpoint", endpoint)
	if ExitCode(err) != 1 || !strings.Contains(stderr, "no rebuild.started carries that run") || strings.Contains(out, "finished") {
		t.Fatalf("exit %d, out %q, stderr %q", ExitCode(err), out, stderr)
	}
}

// Ctrl-C after the run id leaves the run going: no abort is sent, the person is told how to read the run, and the
// process exits 130.
func TestLocalRebuildInterruptedLeavesTheRunGoingAndExits130(t *testing.T) {
	endpoint, got := fakeRouter(t, rebuildStarted, sseHang)
	hung := make(chan struct{})
	sseHung[endpoint] = hung
	interruptAfter(t, hung)
	out, stderr, err := runDoorVerb(t, "", "local", "rebuild", "--graphql-endpoint", endpoint)
	if ExitCode(err) != 130 {
		t.Fatalf("exit %d (%v): %s", ExitCode(err), err, stderr)
	}
	if out != "Rebuild started: run "+rebuildRun+"\n" {
		t.Fatalf("out %q", out)
	}
	for _, want := range []string{rebuildRun, "flmnt local progress --workspace " + doorProjectID, "flmnt local parity --workspace " + doorProjectID} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("stderr %q lacks %q", stderr, want)
		}
	}
	if len(*got) != 2 {
		t.Fatalf("sent %d operations; only the start and the subscription, no abort", len(*got))
	}
}

// interruptAfter makes the verbs' wait end as Ctrl-C ends it, once hung is closed.
func interruptAfter(t *testing.T, hung chan struct{}) {
	t.Helper()
	saved := waitContext
	waitContext = func(parent context.Context) (context.Context, context.CancelFunc) {
		ctx, cancel := context.WithCancel(parent)
		go func() {
			select {
			case <-hung:
				cancel()
			case <-ctx.Done():
			}
		}()
		return ctx, cancel
	}
	t.Cleanup(func() { waitContext = saved })
}
