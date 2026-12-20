package door

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/mmmnt/flmnt-cli/v2/internal/apiclient"
)

// The result subscriptions (rank 204, EXT-05; audit P-1): core's rebuildResult and deletionResult (FLMNT-SPEC-SRV-005's
// subgraph_rebuild_result.feat and subgraph_deletion_result.feat), federated by the router's passthrough
// (FLMNT-SPEC-SRV-007 as amended by ranks 189 and 194). Each answers once, when the run or the deletion has ended, or
// its Absence at once (RQ-7). A client opens one as GraphQL-over-SSE: a POST with Accept: text/event-stream (N1,
// f2f873a8), the router's WebSocket listener staying off.
var (
	docRebuildResult = register("rebuildResult",
		`subscription ($r: ID!) { rebuildResult(run: $r) { __typename ... on RebuildOutcome { run workspace replayed parity { ok differences } at } ... on Absence { status detail } } }`)
	docDeletionResult = register("deletionResult",
		`subscription ($w: ID!) { deletionResult(workspace: $w) { __typename ... on DeletionOutcome { workspace streams at } ... on Absence { status detail } } }`)
)

// ErrNoPayload: the stream ended before it sent the one payload the subscription answers. It is never an outcome.
var ErrNoPayload = errors.New("the subscription's stream ended with no answer")

// ErrStreamSilent: the stream sent nothing for longer than streamSilence. The router keeps a live subscription alive
// (RB-2, 9a78270f: its own keep-alive every 5 s, core's every 10 s), so a silent stream is a dead one.
var ErrStreamSilent = errors.New("the subscription's stream went silent")

// streamSilence bounds how long the reader waits with no bytes from the stream. A run itself has no bound (RB-6).
var streamSilence = 60 * time.Second

// streamClient carries no overall timeout: a subscription is open until the run ends. Silence bounds it instead.
var streamClient = &http.Client{}

// RebuildOutcome is what a rebuild run came to (FLMNT-SPEC-LCY-030).
type RebuildOutcome struct {
	Run       string `json:"run"`
	Workspace string `json:"workspace"`
	Replayed  int    `json:"replayed"`
	Parity    Parity `json:"parity"`
	At        string `json:"at"`
}

// DeletionOutcome is what a workspace's latest deletion came to (FLMNT-SPEC-WSP-011).
type DeletionOutcome struct {
	Workspace string   `json:"workspace"`
	Streams   []string `json:"streams"`
	At        string   `json:"at"`
}

// RebuildResult waits on rebuildResult(run) and answers the run's outcome, or its Absence.
func (c *Client) RebuildResult(ctx context.Context, run string) (*RebuildOutcome, *Absence, error) {
	var out struct {
		RebuildResult json.RawMessage `json:"rebuildResult"`
	}
	if err := c.subscribe(ctx, docRebuildResult, map[string]any{"r": run}, &out); err != nil {
		return nil, nil, err
	}
	return union[RebuildOutcome](out.RebuildResult, "RebuildOutcome")
}

// DeletionResult waits on deletionResult(workspace) and answers the deletion's outcome, or its Absence.
func (c *Client) DeletionResult(ctx context.Context, workspace string) (*DeletionOutcome, *Absence, error) {
	var out struct {
		DeletionResult json.RawMessage `json:"deletionResult"`
	}
	if err := c.subscribe(ctx, docDeletionResult, map[string]any{"w": workspace}, &out); err != nil {
		return nil, nil, err
	}
	return union[DeletionOutcome](out.DeletionResult, "DeletionOutcome")
}

// subscribe opens document as an SSE subscription through the router and decodes its first payload's data into out. A
// refusal in that payload passes through as *apiclient.Refusal; an answer with no event stream (the router's own
// refusal before any subgraph) is read as a query's answer is.
func (c *Client) subscribe(ctx context.Context, document string, variables map[string]any, out any) error {
	token := ""
	if c.auth != nil {
		var err error
		if token, err = c.issueToken(); err != nil {
			return err
		}
	}
	body, err := json.Marshal(map[string]any{"query": document, "variables": variables})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := streamClient.Do(req)
	if err != nil {
		return streamErr(ctx, err)
	}
	defer resp.Body.Close()
	if ct, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); ct != "text/event-stream" {
		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			return &apiclient.WrongAnswerError{Endpoint: c.Endpoint, StatusCode: resp.StatusCode, Body: string(raw)}
		}
		return apiclient.Decode(c.Endpoint, raw, resp.Header.Get("Content-Type"), out)
	}
	watch := time.AfterFunc(streamSilence, func() { cancel(ErrStreamSilent) })
	defer watch.Stop()
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	var event, data string
	for scanner.Scan() {
		watch.Reset(streamSilence)
		line := scanner.Text()
		switch {
		case line == "":
			if event == "next" || (event == "" && data != "") {
				return apiclient.Decode(c.Endpoint, []byte(data), "text/event-stream", out)
			}
			if event == "complete" {
				return ErrNoPayload
			}
			event, data = "", ""
		case strings.HasPrefix(line, ":"):
		case strings.HasPrefix(line, "event:"):
			event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			chunk := strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " ")
			if data != "" {
				data += "\n"
			}
			data += chunk
		}
	}
	if err := scanner.Err(); err != nil {
		return streamErr(ctx, err)
	}
	if ctx.Err() != nil {
		return streamErr(ctx, ctx.Err())
	}
	return ErrNoPayload
}

// streamErr names why a stream ended early: the silence bound, the caller's context, or the transport's own error.
func streamErr(ctx context.Context, err error) error {
	if cause := context.Cause(ctx); cause != nil {
		if errors.Is(cause, ErrStreamSilent) {
			return fmt.Errorf("%w: nothing for %s", ErrStreamSilent, streamSilence)
		}
		return cause
	}
	return err
}

// The run start whose result rebuildResult answers (FLMNT-SPEC-LCY-018 through SRV-005; rank 187, RQ-3 (a)).
var docStartRebuild = register("startRebuild",
	`mutation ($w: ID!) { startRebuild(workspaceId: $w) { status run } }`)

// RunAnswer is a run start's answer: 202 and the id of the run it minted (CQ-2).
type RunAnswer struct {
	Status int     `json:"status"`
	Run    *string `json:"run"`
}

// StartRebuild starts a rebuild of the workspace's projections; the run then advances after the answer.
func (c *Client) StartRebuild(workspaceID string) (RunAnswer, error) {
	var out struct {
		StartRebuild RunAnswer `json:"startRebuild"`
	}
	err := c.send(docStartRebuild, map[string]any{"w": workspaceID}, &out)
	return out.StartRebuild, err
}

// The export's and the import's run starts and their streamed results (rank 193, FLQ-2; FLMNT-SPEC-SRV-005's
// subgraph_snapshot_runs.feat and subgraph_snapshot_results.feat), sent by `flmnt export` and `flmnt import` (rank
// 206). `path` is a bare file name in the node's one exports directory (XQ-1, c927cc37).
var (
	docStartExport = register("startExport",
		`mutation ($p: String!, $w: String) { startExport(path: $p, workspace: $w) { status run } }`)
	docStartImport = register("startImport",
		`mutation ($p: String!, $a: String) { startImport(path: $p, as: $a) { status run } }`)
	docExportResult = register("exportResult",
		`subscription ($r: ID!) { exportResult(run: $r) { __typename ... on ExportOutcome { run path workspaces streams revisions at } ... on Absence { status detail } } }`)
	docImportResult = register("importResult",
		`subscription ($r: ID!) { importResult(run: $r) { __typename ... on ImportOutcome { run path workspaces entries rebuilt { workspace replayed parity { ok differences } } at } ... on Absence { status detail } } }`)
)

// ExportOutcome is what an export run came to (FLMNT-SPEC-LCY-034): Path is the archive's path inside core,
// /var/lib/flmnt/exports/<name>.
type ExportOutcome struct {
	Run        string   `json:"run"`
	Path       string   `json:"path"`
	Workspaces []string `json:"workspaces"`
	Streams    []string `json:"streams"`
	Revisions  []int    `json:"revisions"`
	At         string   `json:"at"`
}

// ImportedRebuild is one workspace an import run rebuilt, a failed one included.
type ImportedRebuild struct {
	Workspace string `json:"workspace"`
	Replayed  int    `json:"replayed"`
	Parity    Parity `json:"parity"`
}

// ImportOutcome is what an import run came to (FLMNT-SPEC-LCY-035).
type ImportOutcome struct {
	Run        string            `json:"run"`
	Path       string            `json:"path"`
	Workspaces []string          `json:"workspaces"`
	Entries    int               `json:"entries"`
	Rebuilt    []ImportedRebuild `json:"rebuilt"`
	At         string            `json:"at"`
}

// optional is a GraphQL variable that is null when s is empty.
func optional(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// StartExport starts an export of the workspace named (as given, a name or an id), or of every live workspace when
// workspace is empty, into the bare file name path in the node's exports directory.
func (c *Client) StartExport(path, workspace string) (RunAnswer, error) {
	var out struct {
		StartExport RunAnswer `json:"startExport"`
	}
	err := c.send(docStartExport, map[string]any{"p": path, "w": optional(workspace)}, &out)
	return out.StartExport, err
}

// StartImport starts an import of the archive at the bare file name path in the node's exports directory, under the
// name as when one is given.
func (c *Client) StartImport(path, as string) (RunAnswer, error) {
	var out struct {
		StartImport RunAnswer `json:"startImport"`
	}
	err := c.send(docStartImport, map[string]any{"p": path, "a": optional(as)}, &out)
	return out.StartImport, err
}

// ExportResult waits on exportResult(run) and answers the run's outcome, or its Absence.
func (c *Client) ExportResult(ctx context.Context, run string) (*ExportOutcome, *Absence, error) {
	var out struct {
		ExportResult json.RawMessage `json:"exportResult"`
	}
	if err := c.subscribe(ctx, docExportResult, map[string]any{"r": run}, &out); err != nil {
		return nil, nil, err
	}
	return union[ExportOutcome](out.ExportResult, "ExportOutcome")
}

// ImportResult waits on importResult(run) and answers the run's outcome, or its Absence.
func (c *Client) ImportResult(ctx context.Context, run string) (*ImportOutcome, *Absence, error) {
	var out struct {
		ImportResult json.RawMessage `json:"importResult"`
	}
	if err := c.subscribe(ctx, docImportResult, map[string]any{"r": run}, &out); err != nil {
		return nil, nil, err
	}
	return union[ImportOutcome](out.ImportResult, "ImportOutcome")
}
