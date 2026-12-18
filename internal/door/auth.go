package door

import (
	"errors"
	"net/url"

	"github.com/mmmnt/flmnt-cli/v2/internal/apiclient"
)

// Auth is how the CLI authenticates at the door (MR-19, SQ-1, flmnt decisions 853be73c and 44fe5834): before each
// operation it asks core for a connection token with its host url, the host credential at /h/, client=flmnt-cli and
// a workspace, and then sends the operation with that token as its bearer. A token lives 60 seconds, so each
// operation gets its own, as the MCP's requests do.
type Auth struct {
	// Credential is the host credential the keychain holds (HA-1); it travels only in the token request's target.
	Credential string
	// Host is the loopback host:port the target is addressed to.
	Host string
	// Workspace is the id the token's url names (HA-2): the operation's own workspace once resolved, else the
	// checkout's project_id. It does not bind a host act (SQ-2).
	Workspace string
	// NodeLevel asks for the token naming no workspace (FW-2, flmnt decision baf7315c): core signs it node:host and
	// workspaces:all alone, enough for the workspace registry's commands and list on a node that may hold none.
	NodeLevel bool
	// Client is the tool name the host url declares, from which core derives the client id the token names: the CLI's
	// own (flmnt-cli) when empty; `flmnt token` asks for flmnt-app's (rank 213, flmnt decision ac216ce8).
	Client string
}

// cliClient is the client name the CLI's host url declares; core derives the CLI's client id from it (SQ-1).
const cliClient = "flmnt-cli"

var docIssueConnectionToken = register("issueConnectionToken",
	`mutation ($t: String!, $h: JSON!) { issueConnectionToken(target: $t, headers: $h) { token } }`)

// ErrNoWorkspace: the token's url needs a workspace id, and none was given or declared. The remedy is the command's
// to name, from the flags it has.
var ErrNoWorkspace = errors.New("no workspace for the connection token")

// NewAuthenticated builds a client that issues a connection token before each operation.
func NewAuthenticated(endpoint string, a Auth) (*Client, error) {
	c, err := New(endpoint, "")
	if err != nil {
		return nil, err
	}
	c.auth = &a
	return c, nil
}

// issueToken asks core for this operation's connection token.
func (c *Client) issueToken() (string, error) {
	client := c.auth.Client
	if client == "" {
		client = cliClient
	}
	target := "/h/" + c.auth.Credential + "/mcp?client=" + url.QueryEscape(client)
	switch {
	case c.auth.NodeLevel:
	case c.auth.Workspace == "":
		return "", ErrNoWorkspace
	default:
		target += "&workspace=" + url.QueryEscape(c.auth.Workspace)
	}
	var out struct {
		IssueConnectionToken struct {
			Token string `json:"token"`
		} `json:"issueConnectionToken"`
	}
	err := apiclient.New(c.Endpoint, "").Query(docIssueConnectionToken, map[string]any{"t": target, "h": map[string]string{"Host": c.auth.Host}}, &out)
	return out.IssueConnectionToken.Token, err
}

// IssueToken asks core for one connection token, sixty seconds long, for the client, workspace or node level this
// client was built with (rank 213).
func (c *Client) IssueToken() (string, error) {
	if c.auth == nil {
		return "", errors.New("no host credential to issue a connection token with")
	}
	return c.issueToken()
}

// UseWorkspace makes id the workspace the following operations' tokens name: an operation's own workspace, once a
// name has been resolved to it.
func (c *Client) UseWorkspace(id string) {
	if c.auth != nil {
		c.auth.Workspace = id
	}
}

// sendNodeLevel sends document as send does, but with the node-level token whatever workspace the client names: for
// an operation that needs node:host alone and runs before a workspace is known.
func (c *Client) sendNodeLevel(document string, variables map[string]any, out any) error {
	if c.auth == nil {
		return c.send(document, variables, out)
	}
	saved := *c.auth
	c.auth.NodeLevel = true
	defer func() { *c.auth = saved }()
	return c.send(document, variables, out)
}
