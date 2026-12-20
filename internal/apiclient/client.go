package apiclient

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/mmmnt/flmnt-cli/v2/internal/httpx"
)

func MapWorkspaceError(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "Access denied"):
		return errors.New("not permitted — you must be the workspace owner (or a member to read it)")
	case strings.Contains(msg, "user_not_found"):
		return errors.New("no user found with that username")
	case strings.Contains(msg, "cannot_add_owner_as_member"):
		return errors.New("the owner is already a member; cannot add the owner")
	case strings.Contains(msg, "cannot_remove_owner"):
		return errors.New("cannot remove the workspace owner")
	case strings.Contains(msg, "workspace_not_found"):
		return errors.New("workspace not found")
	case strings.Contains(msg, "TransactionCanceled") || strings.Contains(msg, "ConditionalCheckFailed"):
		return errors.New("a workspace with that name already exists")
	case strings.Contains(msg, "UNAUTHENTICATED"):
		return errors.New("not logged in or token expired; run `flmnt login`")
	default:
		return err
	}
}

type Client struct {
	endpoint    string
	accessToken string
	httpClient  *http.Client
}

func New(endpoint, accessToken string) *Client {
	return &Client{
		endpoint:    endpoint,
		accessToken: accessToken,
		httpClient:  httpx.Client,
	}
}

type gqlRequest struct {
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables,omitempty"`
}

type gqlError struct {
	Message    string `json:"message"`
	Extensions struct {
		refusalExtensions
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	} `json:"extensions"`
}

// gqlErrorMessage unwraps the federated-router envelope: when the Cosmo router
// wraps a subgraph failure it reports "Failed to fetch from Subgraph 'x'" at the
// top level and puts the real subgraph error under extensions.errors[]. Prefer
// the nested message so MapWorkspaceError can recognize it.
func gqlErrorMessage(e gqlError) string {
	if len(e.Extensions.Errors) > 0 && e.Extensions.Errors[0].Message != "" {
		return e.Extensions.Errors[0].Message
	}
	return e.Message
}

type gqlResponse struct {
	Data   json.RawMessage `json:"data"`
	Errors []gqlError      `json:"errors,omitempty"`
}

func (c *Client) Query(query string, variables map[string]any, out any) error {
	reqBody, err := json.Marshal(gqlRequest{Query: query, Variables: variables})
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, c.endpoint, bytes.NewReader(reqBody))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.accessToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.accessToken)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return &WrongAnswerError{Endpoint: c.endpoint, StatusCode: resp.StatusCode, Body: string(raw)}
	}
	return Decode(c.endpoint, raw, resp.Header.Get("Content-Type"), out)
}

// Decode reads one GraphQL response answered with HTTP 200 from endpoint: its data into out, or its first error as a
// refusal (FLMNT-ADR-003 §1) or a plain error; a body that is not a GraphQL response is a WrongAnswerError. A query's
// body and one payload of a subscription's event stream are read alike.
func Decode(endpoint string, raw []byte, contentType string, out any) error {
	var envelope gqlResponse
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return &WrongAnswerError{Endpoint: endpoint, StatusCode: http.StatusOK, Body: string(raw), NotGraphQL: true, ContentType: contentType}
	}
	if envelope.Data == nil && len(envelope.Errors) == 0 {
		// JSON, but neither data nor errors: some other service answered, not a GraphQL router.
		return &WrongAnswerError{Endpoint: endpoint, StatusCode: http.StatusOK, Body: string(raw), NotGraphQL: true, ContentType: contentType}
	}
	if len(envelope.Errors) > 0 {
		if refusal := refusalFrom(envelope.Errors[0]); refusal != nil {
			return refusal
		}
		return fmt.Errorf("graphql error: %s", gqlErrorMessage(envelope.Errors[0]))
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(envelope.Data, out)
}
