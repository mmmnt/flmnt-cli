package connect

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/mmmnt/flmnt-cli/v2/internal/apiclient"
	"github.com/mmmnt/flmnt-cli/v2/internal/httpx"
)

// Route is the guest connect route on the host's origin (FLMNT-SPEC-SRV-012).
const Route = "/connect"

// Opening is OpenConnection's input, the route's fixed body: the code, and the actor the connection is for. It
// names no workspace and no actor header travels with it (GR-3; SRV-012's enforce).
type Opening struct {
	Code     string `json:"code"`
	Sub      string `json:"sub"`
	ClientID string `json:"clientId"`
}

// Opened is the route's 201: the connection and its credential, given out once.
type Opened struct {
	ConnectionID string `json:"connectionId"`
	Token        string `json:"token"`
}

// Open issues OpenConnection through the host's guest connect route.
func Open(origin string, opening Opening) (Opened, error) {
	raw, err := json.Marshal(opening)
	if err != nil {
		return Opened{}, err
	}
	req, err := http.NewRequest(http.MethodPost, origin+Route, bytes.NewReader(raw))
	if err != nil {
		return Opened{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpx.Client.Do(req)
	if err != nil {
		return Opened{}, fmt.Errorf("%s did not answer, so nothing was opened (flmnt does nothing about the network: the host's url is the host's to keep up): %v", origin, err)
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	if err != nil {
		return Opened{}, err
	}
	if resp.StatusCode != http.StatusCreated {
		var r refusal
		if json.Unmarshal(answer, &r) == nil && r.Code != "" {
			return Opened{}, &apiclient.Refusal{Message: r.Code, Code: r.Code, Detail: firstNonEmpty(r.Sentence, r.Detail), Remedy: r.Remedy, Status: r.Status, Context: r.Context, Details: r.Details}
		}
		var f fault
		if resp.StatusCode == http.StatusServiceUnavailable && json.Unmarshal(answer, &f) == nil && f.Retryable {
			return Opened{}, fmt.Errorf("%s; nothing was opened, so try again", f.Error)
		}
		if resp.StatusCode == http.StatusBadRequest && json.Unmarshal(answer, &f) == nil {
			return Opened{}, fmt.Errorf("the host refused the request as malformed (%s): a defect of this CLI, not of your code; please report it", f.Error)
		}
		return Opened{}, noRoute(origin, resp.StatusCode)
	}
	var opened Opened
	if json.Unmarshal(answer, &opened) != nil || opened.Token == "" {
		return Opened{}, noRoute(origin, resp.StatusCode)
	}
	return opened, nil
}

func noRoute(origin string, status int) error {
	return fmt.Errorf("%s answered %d, not as flmnt's guest connect route does: the host's flmnt serves no guest connect route; ask the host to run a flmnt that does", origin, status)
}

// maxAnswer bounds what the CLI reads of the route's answer.
const maxAnswer = 1 << 20

// fault is the route's fault body, {error, retryable}.
type fault struct {
	Error     string `json:"error"`
	Retryable bool   `json:"retryable"`
}

// refusal is FLMNT-ADR-003 §1's HTTP body, a refusal under its own status, passed through unchanged.
type refusal struct {
	Code     string         `json:"code"`
	Sentence string         `json:"sentence"`
	Detail   string         `json:"detail"`
	Remedy   string         `json:"remedy"`
	Status   int            `json:"status"`
	Context  string         `json:"context"`
	Details  map[string]any `json:"details"`
}

// firstNonEmpty is the first of values that is not empty: a refusal's sentence (FLMNT-ADR-003 §1, the host url's
// body), else the detail GraphQL extensions carry.
func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
