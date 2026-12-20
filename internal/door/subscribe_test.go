package door

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mmmnt/flmnt-cli/v2/internal/apiclient"
)

// sseRequest is what the SSE double was sent.
type sseRequest struct {
	Method    string
	Accept    string
	Auth      string
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables"`
}

// sseDoor is a router double: it answers issueConnectionToken with a token, and a subscription with the frames given,
// as text/event-stream, flushing each one. A frames value starting with "{" is answered as application/json instead,
// with the status given: the router's own refusal before any stream opens.
func sseDoor(t *testing.T, status int, frames ...string) (*Client, *[]sseRequest) {
	t.Helper()
	var got []sseRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var s sseRequest
		_ = json.NewDecoder(r.Body).Decode(&s)
		s.Method, s.Accept, s.Auth = r.Method, r.Header.Get("Accept"), r.Header.Get("Authorization")
		if strings.Contains(s.Query, "issueConnectionToken") {
			_, _ = io.WriteString(w, `{"data":{"issueConnectionToken":{"token":"connection-token"}}}`)
			return
		}
		got = append(got, s)
		if len(frames) == 1 && strings.HasPrefix(frames[0], "{") {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = io.WriteString(w, frames[0])
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(status)
		for _, f := range frames {
			if f == "hang" {
				<-r.Context().Done()
				return
			}
			_, _ = io.WriteString(w, f)
			w.(http.Flusher).Flush()
		}
	}))
	t.Cleanup(srv.Close)
	c, err := NewAuthenticated(srv.URL+"/graphql", Auth{Credential: "host-credential", Host: "127.0.0.1:8000", NodeLevel: true})
	if err != nil {
		t.Fatal(err)
	}
	return c, &got
}

const runID = "0f1e2d3c-4b5a-4c6d-8e7f-90a1b2c3d4e5"

// The payload FLMNT-SPEC-SRV-007's rebuild scenario predicts through the router (subgraph_rebuild_result.feat's ended run).
const rebuildOutcomeFrame = "event: next\ndata: {\"data\":{\"rebuildResult\":{\"__typename\":\"RebuildOutcome\",\"run\":\"" + runID + "\",\"workspace\":\"6f9619ff-8b86-4d11-b42d-00c04fc964ff\",\"replayed\":3,\"parity\":{\"ok\":true,\"differences\":[]},\"at\":\"2026-12-13T09:00:05.000Z\"}}}\n\n"

const completeFrame = "event: complete\ndata: \n\n"

/*
Rank 204 (EXT-05, audit P-1): the CLI reads one subscription over GraphQL-over-SSE through the router (FLMNT-SPEC-SRV-007's
passthrough): a POST with Accept: text/event-stream, under the connection token every call already carries
(issueConnectionToken, then the bearer; MR-19). It answers the one payload the subscription sends.
*/
func TestASubscriptionIsAPostForAnEventStreamUnderTheConnectionToken(t *testing.T) {
	c, got := sseDoor(t, 200, ":keep-alive\n\n", rebuildOutcomeFrame, completeFrame)
	outcome, absent, err := c.RebuildResult(context.Background(), runID)
	if err != nil {
		t.Fatal(err)
	}
	if absent != nil || outcome == nil {
		t.Fatalf("outcome %+v, absence %+v", outcome, absent)
	}
	if outcome.Run != runID || outcome.Replayed != 3 || !outcome.Parity.OK || outcome.At != "2026-12-13T09:00:05.000Z" {
		t.Fatalf("outcome %+v", outcome)
	}
	if len(*got) != 1 {
		t.Fatalf("sent %d subscriptions", len(*got))
	}
	s := (*got)[0]
	if s.Method != http.MethodPost || s.Accept != "text/event-stream" || s.Auth != "Bearer connection-token" {
		t.Fatalf("sent %s, Accept %q, Authorization %q", s.Method, s.Accept, s.Auth)
	}
	if !strings.Contains(s.Query, "subscription") || !strings.Contains(s.Query, "rebuildResult") || s.Variables["r"] != runID {
		t.Fatalf("sent %q with %v", s.Query, s.Variables)
	}
}

// An Absence is data (CD-5): the subscription answers it at once for a run no rebuild.started carries (RQ-7).
func TestASubscriptionsAbsenceIsAnsweredAsData(t *testing.T) {
	c, _ := sseDoor(t, 200, "event: next\ndata: {\"data\":{\"deletionResult\":{\"__typename\":\"Absence\",\"status\":\"not_found\",\"detail\":\"no deletion names that workspace\"}}}\n\n", completeFrame)
	outcome, absent, err := c.DeletionResult(context.Background(), "a3bb189e-8bf9-4888-9912-ace4e6543002")
	if err != nil {
		t.Fatal(err)
	}
	if outcome != nil || absent == nil || absent.Status != "not_found" || absent.Detail != "no deletion names that workspace" {
		t.Fatalf("outcome %+v, absence %+v", outcome, absent)
	}
}

// The deletion's outcome, as the router's deletion scenario predicts it (subgraph_deletion_result.feat).
func TestADeletionsOutcomeIsRead(t *testing.T) {
	c, _ := sseDoor(t, 200, "event: next\ndata: {\"data\":{\"deletionResult\":{\"__typename\":\"DeletionOutcome\",\"workspace\":\"a3bb189e-8bf9-4888-9912-ace4e6543002\",\"streams\":[\"a3bb189e-8bf9-4888-9912-ace4e6543002::domain\"],\"at\":\"2026-12-14T09:59:11.000Z\"}}}\n\n", completeFrame)
	outcome, absent, err := c.DeletionResult(context.Background(), "a3bb189e-8bf9-4888-9912-ace4e6543002")
	if err != nil || absent != nil {
		t.Fatalf("err %v, absence %+v", err, absent)
	}
	if outcome.Workspace != "a3bb189e-8bf9-4888-9912-ace4e6543002" || len(outcome.Streams) != 1 || outcome.At != "2026-12-14T09:59:11.000Z" {
		t.Fatalf("outcome %+v", outcome)
	}
}

// A refusal in the stream passes through with its errors[0].extensions unchanged (CD-4).
func TestARefusalInTheStreamPassesThroughWithItsExtensions(t *testing.T) {
	c, _ := sseDoor(t, 200, "event: next\ndata: {\"data\":null,\"errors\":[{\"message\":\"WORKSPACE_NOT_FOUND\",\"extensions\":{\"code\":\"WORKSPACE_NOT_FOUND\",\"detail\":\"no live workspace\",\"remedy\":\"list them\",\"status\":404,\"context\":\"workspaces\",\"details\":{\"workspace\":\"x\"}}}]}\n\n", completeFrame)
	_, _, err := c.RebuildResult(context.Background(), runID)
	var r *apiclient.Refusal
	if !errors.As(err, &r) {
		t.Fatalf("expected a refusal, got %v", err)
	}
	if r.Code != "WORKSPACE_NOT_FOUND" || r.Detail != "no live workspace" || r.Remedy != "list them" || r.Status != 404 || r.Context != "workspaces" || r.Details["workspace"] != "x" {
		t.Fatalf("refusal %+v", r)
	}
}

// A stream that closes with no payload is an error, never an outcome.
func TestAStreamClosedWithNoPayloadIsAnError(t *testing.T) {
	for name, frames := range map[string][]string{
		"completed": {":keep-alive\n\n", completeFrame},
		"cut":       {":keep-alive\n\n"},
	} {
		c, _ := sseDoor(t, 200, frames...)
		outcome, absent, err := c.RebuildResult(context.Background(), runID)
		if !errors.Is(err, ErrNoPayload) || outcome != nil || absent != nil {
			t.Fatalf("%s: outcome %+v, absence %+v, err %v", name, outcome, absent, err)
		}
	}
}

// The router's own refusal opens no stream (FLMNT-SPEC-SRV-007: a bearer its JWT check refuses, HTTP 401): it is
// answered as any request the router answers wrongly.
func TestTheRoutersOwnRefusalOpensNoStream(t *testing.T) {
	c, _ := sseDoor(t, 401, `{"errors":[{"message":"unauthorized"}]}`)
	_, _, err := c.RebuildResult(context.Background(), runID)
	w, ok := apiclient.AnsweredWrongly(err)
	if !ok || w.StatusCode != 401 {
		t.Fatalf("expected the router's 401, got %v", err)
	}
}

// A refusal the router answers as JSON with no stream (a validation or a domain refusal before the subscription
// starts) passes through as a refusal too.
func TestARefusalAnsweredWithNoStreamPassesThrough(t *testing.T) {
	c, _ := sseDoor(t, 200, `{"data":null,"errors":[{"message":"RUN_OPEN","extensions":{"code":"RUN_OPEN","detail":"a run is open"}}]}`)
	_, _, err := c.RebuildResult(context.Background(), runID)
	var r *apiclient.Refusal
	if !errors.As(err, &r) || r.Code != "RUN_OPEN" {
		t.Fatalf("expected RUN_OPEN, got %v", err)
	}
}

// Waiting ends when the caller's context does (Ctrl-C): the reader returns the context's error and sends nothing more.
func TestWaitingEndsWithTheCallersContext(t *testing.T) {
	c, got := sseDoor(t, 200, ":keep-alive\n\n", "hang")
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(100 * time.Millisecond); cancel() }()
	_, _, err := c.RebuildResult(ctx, runID)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if len(*got) != 1 {
		t.Fatalf("sent %d subscriptions", len(*got))
	}
}

// A stream that goes silent past the bound is cut: the router keeps a live subscription alive every few seconds
// (RB-2), so silence means the stream is dead, and waiting on it would hang the verb.
func TestASilentStreamIsCut(t *testing.T) {
	saved := streamSilence
	streamSilence = 100 * time.Millisecond
	t.Cleanup(func() { streamSilence = saved })
	c, _ := sseDoor(t, 200, ":keep-alive\n\n", "hang")
	_, _, err := c.RebuildResult(context.Background(), runID)
	if !errors.Is(err, ErrStreamSilent) {
		t.Fatalf("expected ErrStreamSilent, got %v", err)
	}
}

// Rank 206: the export's outcome, as subgraph_snapshot_results.feat predicts it, its path inside core.
func TestAnExportsOutcomeIsRead(t *testing.T) {
	c, got := sseDoor(t, 200, "event: next\ndata: {\"data\":{\"exportResult\":{\"__typename\":\"ExportOutcome\",\"run\":\"2c3d4e5f-6a7b-4c8d-9e0f-1a2b3c4d5e6f\",\"path\":\"/var/lib/flmnt/exports/field-notes.flmnt\",\"workspaces\":[\"6f9619ff-8b86-4d11-b42d-00c04fc964ff\"],\"streams\":[\"6f9619ff-8b86-4d11-b42d-00c04fc964ff::domain\"],\"revisions\":[2],\"at\":\"2026-12-14T10:00:04.000Z\"}}}\n\n", completeFrame)
	outcome, absent, err := c.ExportResult(context.Background(), "2c3d4e5f-6a7b-4c8d-9e0f-1a2b3c4d5e6f")
	if err != nil || absent != nil {
		t.Fatalf("err %v, absence %+v", err, absent)
	}
	if outcome.Path != "/var/lib/flmnt/exports/field-notes.flmnt" || len(outcome.Workspaces) != 1 || outcome.Revisions[0] != 2 || outcome.At != "2026-12-14T10:00:04.000Z" {
		t.Fatalf("outcome %+v", outcome)
	}
	if !strings.Contains((*got)[0].Query, "exportResult") || (*got)[0].Variables["r"] != "2c3d4e5f-6a7b-4c8d-9e0f-1a2b3c4d5e6f" {
		t.Fatalf("sent %+v", (*got)[0])
	}
}

// Rank 206: the import's outcome, each workspace's rebuild and parity included.
func TestAnImportsOutcomeIsRead(t *testing.T) {
	c, _ := sseDoor(t, 200, "event: next\ndata: {\"data\":{\"importResult\":{\"__typename\":\"ImportOutcome\",\"run\":\"3e7a1c2d-4b5e-4f60-8a71-9b2c3d4e5f60\",\"path\":\"/var/lib/flmnt/exports/ledger.flmnt\",\"workspaces\":[\"a3bb189e-8bf9-4888-9912-ace4e6543002\"],\"entries\":1,\"rebuilt\":[{\"workspace\":\"a3bb189e-8bf9-4888-9912-ace4e6543002\",\"replayed\":1,\"parity\":{\"ok\":true,\"differences\":[]}}],\"at\":\"2026-12-14T11:00:02.000Z\"}}}\n\n", completeFrame)
	outcome, absent, err := c.ImportResult(context.Background(), "3e7a1c2d-4b5e-4f60-8a71-9b2c3d4e5f60")
	if err != nil || absent != nil {
		t.Fatalf("err %v, absence %+v", err, absent)
	}
	if outcome.Entries != 1 || len(outcome.Rebuilt) != 1 || !outcome.Rebuilt[0].Parity.OK || outcome.Rebuilt[0].Replayed != 1 {
		t.Fatalf("outcome %+v", outcome)
	}
}
