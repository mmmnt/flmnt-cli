package cmd

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mmmnt/flmnt-cli/v2/internal/auth"
)

const fieldNotesID = "6f9619ff-8b86-4d11-b42d-00c04fc964ff"

const (
	deletionStarted = `{"data":{"deleteWorkspace":{"status":201}}}`
	deletionEnded   = "event: next\ndata: {\"data\":{\"deletionResult\":{\"__typename\":\"DeletionOutcome\",\"workspace\":\"" + fieldNotesID + "\",\"streams\":[\"" + fieldNotesID + "::domain\",\"" + fieldNotesID + "::plan\"],\"at\":\"2026-12-14T09:59:11.000Z\"}}}\n\nevent: complete\n\n"
	deletionAbsent  = "event: next\ndata: {\"data\":{\"deletionResult\":{\"__typename\":\"Absence\",\"status\":\"not_found\",\"detail\":\"no deletion names that workspace\"}}}\n\nevent: complete\n\n"
)

// deleteDoor is this machine's node for `workspace delete`: it lists field notes, answers deleteWorkspace with start,
// and answers deletionResult with the event stream given, or holds it open (sseHang) and closes hung once it does.
func deleteDoor(t *testing.T, start, stream string, hung chan struct{}) (string, *[]string) {
	t.Helper()
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q, _ := decodeGQL(t, r)
		queries = append(queries, q)
		switch {
		case strings.Contains(q, "deletionResult"):
			w.Header().Set("Content-Type", "text/event-stream")
			if stream == sseHang {
				_, _ = io.WriteString(w, ":keep-alive\n\n")
				w.(http.Flusher).Flush()
				close(hung)
				<-r.Context().Done()
				return
			}
			_, _ = io.WriteString(w, stream)
		case strings.Contains(q, "deleteWorkspace"):
			_, _ = io.WriteString(w, start)
		default:
			writeData(w, map[string]any{"listWorkspaces": map[string]any{"workspaces": []any{fieldNotes}}})
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/graphql", &queries
}

func activeFieldNotes(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	_ = auth.SaveConfig(auth.CLIConfig{ActiveWorkspaceID: fieldNotesID, ActiveWorkspaceName: "field notes"})
}

/*
Rank 207 (EXT-05, audit P-4; Q3 (a), 1f8fcc61): on this machine `workspace delete` sends deleteWorkspace, prints the
workspace id (a deletion has no run id; deletionResult keys on the workspace), then waits on deletionResult and prints
the outcome, the streams its purge listed and when it finished. It clears the active workspace only once the outcome
arrives.
*/
func TestLocalWorkspaceDeleteWaitsOnTheErasureThenClearsActive(t *testing.T) {
	activeFieldNotes(t)
	url, queries := deleteDoor(t, deletionStarted, deletionEnded, nil)
	out, err := runLocalWorkspaceArgs(t, url, "delete", "field notes", "--yes")
	if err != nil {
		t.Fatal(err)
	}
	want := "Deletion of field notes started: workspace " + fieldNotesID + "\n" +
		"Deleted field notes: 2 stream(s) purged (2026-12-14T09:59:11.000Z)\n"
	if out != want {
		t.Fatalf("got %q", out)
	}
	if n := len(*queries); n != 3 || !strings.Contains((*queries)[2], "subscription") {
		t.Fatalf("sent %q", *queries)
	}
	if cfg, _ := auth.LoadConfig(); cfg.ActiveWorkspaceID != "" {
		t.Fatalf("active %+v", cfg)
	}
}

// An Absence is no outcome: it is printed, exits 1, and the active workspace stays.
func TestLocalWorkspaceDeletesAbsenceExitsOneAndKeepsActive(t *testing.T) {
	activeFieldNotes(t)
	url, _ := deleteDoor(t, deletionStarted, deletionAbsent, nil)
	_, stderr, err := runLocalWorkspaceArgsErr(t, url, "delete", "field notes", "--yes")
	if ExitCode(err) != 1 || !strings.Contains(stderr, "no deletion names that workspace") {
		t.Fatalf("exit %d, stderr %q", ExitCode(err), stderr)
	}
	if cfg, _ := auth.LoadConfig(); cfg.ActiveWorkspaceID != fieldNotesID {
		t.Fatalf("active %+v", cfg)
	}
}

// A refusal passes through, WRITES_PAUSED (an export holds the pause) among them: exit 1, nothing waited on, and the
// active workspace stays.
func TestLocalWorkspaceDeletePassesARefusalThrough(t *testing.T) {
	activeFieldNotes(t)
	url, queries := deleteDoor(t, refusal("WRITES_PAUSED"), deletionEnded, nil)
	out, stderr, err := runLocalWorkspaceArgsErr(t, url, "delete", "field notes", "--yes")
	if ExitCode(err) != 1 || out != "" || !strings.HasPrefix(stderr, "WRITES_PAUSED: refused WRITES_PAUSED\n") {
		t.Fatalf("exit %d, out %q, stderr %q", ExitCode(err), out, stderr)
	}
	if len(*queries) != 2 {
		t.Fatalf("sent %q", *queries)
	}
	if cfg, _ := auth.LoadConfig(); cfg.ActiveWorkspaceID != fieldNotesID {
		t.Fatalf("active %+v", cfg)
	}
}

// Ctrl-C leaves the Erasure going: the process exits 130 and the active workspace is left set.
func TestLocalWorkspaceDeleteInterruptedLeavesTheErasureGoingAndActiveSet(t *testing.T) {
	activeFieldNotes(t)
	hung := make(chan struct{})
	url, _ := deleteDoor(t, deletionStarted, sseHang, hung)
	interruptAfter(t, hung)
	out, stderr, err := runLocalWorkspaceArgsErr(t, url, "delete", "field notes", "--yes")
	if ExitCode(err) != 130 || out != "Deletion of field notes started: workspace "+fieldNotesID+"\n" {
		t.Fatalf("exit %d, out %q, stderr %q", ExitCode(err), out, stderr)
	}
	if !strings.Contains(stderr, "goes on") || !strings.Contains(stderr, "flmnt workspace list") {
		t.Fatalf("stderr %q", stderr)
	}
	if cfg, _ := auth.LoadConfig(); cfg.ActiveWorkspaceID != fieldNotesID {
		t.Fatalf("active %+v", cfg)
	}
}

// runLocalWorkspaceArgsErr is runLocalWorkspaceArgs, keeping stderr.
func runLocalWorkspaceArgsErr(t *testing.T, gqlURL string, args ...string) (string, string, error) {
	t.Helper()
	var stdout, stderr string
	var err error
	withNodeDoor(t, gqlURL, func() {
		stdout, stderr, err = runWorkspaceArgs(t, "http://127.0.0.1:1/unused", append(args, "--server-url", "http://127.0.0.1:8000/mcp")...)
	})
	return stdout, stderr, err
}
