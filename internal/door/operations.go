package door

import (
	"crypto/rand"
	"encoding/json"
	"fmt"

	"github.com/mmmnt/flmnt-cli/v2/internal/apiclient"
)

// The documents, one per operation of SRV-005's Phase 3 slice that a host verb sends. openConnection is
// not here: a remote guest's `flmnt setup` reaches it through the host's MCP url, by a relay that is a new
// MCP door row after the freeze (CD-3), and it is never sent through this machine's router.
var (
	docWorkspaceLookup = register("workspaceLookup",
		`query ($w: String!) { workspaceLookup(workspace: $w) { id name by at } }`)
	docCreateInvite = register("createInvite",
		`mutation ($w: ID!, $r: String, $k: String) { createInvite(workspace: $w, role: $r, idempotencyKey: $k) { status inviteId code } }`)
	docListConnections = register("listConnections",
		`query { listConnections { people { sub inviteId workspace role tools { clientId connectionId openedAt lastSeen } } host { clientId connectionId workspace openedAt lastSeen } } }`)
	docChangeRole = register("changeRole",
		`mutation ($s: ID!, $r: String!, $w: ID) { changeRole(sub: $s, role: $r, workspace: $w) { status } }`)
	docDeleteInvite = register("deleteInvite",
		`mutation ($s: ID!, $w: ID) { deleteInvite(sub: $s, workspace: $w) { status } }`)
	docDeleteConnection = register("deleteConnection",
		`mutation ($s: ID!, $c: ID!, $w: ID) { deleteConnection(sub: $s, clientId: $c, workspace: $w) { status } }`)
	docParityResult = register("parityResult",
		`query ($w: ID!) { parityResult(workspace: $w) { __typename ... on ParityResult { workspace parity { ok differences } at } ... on Absence { status detail } } }`)
	docRebuildProgress = register("rebuildProgress",
		`query ($w: ID!) { rebuildProgress(workspace: $w) { __typename ... on RebuildProgress { workspace replayed at } ... on Absence { status detail } } }`)
)

// Workspace is WorkspaceLookup's answer.
type Workspace struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	By   string `json:"by"`
	At   string `json:"at"`
}

// LookupWorkspace resolves a name or an id to the live workspace it names (CD-8; ids first, then names,
// WL-2). A miss is the door's WORKSPACE_NOT_FOUND, passed through. A name is resolved before any workspace is known,
// and workspaceLookup asks node:host alone, so it is sent with the node-level token (FW-2; D3, the v2.4.0 release
// candidate).
func (c *Client) LookupWorkspace(nameOrID string) (Workspace, error) {
	var out struct {
		WorkspaceLookup Workspace `json:"workspaceLookup"`
	}
	if err := c.sendNodeLevel(docWorkspaceLookup, map[string]any{"w": nameOrID}, &out); err != nil {
		return Workspace{}, err
	}
	return out.WorkspaceLookup, nil
}

// Invite is createInvite's acknowledgement: the code under a 201 only, null under a keyed repeat's 200.
type Invite struct {
	Status   int     `json:"status"`
	InviteID string  `json:"inviteId"`
	Code     *string `json:"code"`
}

// inviteAttempts is how many times one invocation sends createInvite when the send's outcome is unknown
// (nothing answered: refused, reset, timed out). Every attempt carries the invocation's one key, so a
// send that did land answers its repeat 200 with no code (CD-11, cdd2494e).
const inviteAttempts = 3

// CreateInvite mints an invite for one workspace and one role, under one idempotency key minted for this
// call and reused on its own retries.
func (c *Client) CreateInvite(workspaceID, role string) (Invite, error) {
	key := c.newKey()
	vars := map[string]any{"w": workspaceID, "k": key}
	if role != "" {
		vars["r"] = role
	}
	var err error
	for attempt := 0; attempt < inviteAttempts; attempt++ {
		var out struct {
			CreateInvite Invite `json:"createInvite"`
		}
		err = c.send(docCreateInvite, vars, &out)
		if err == nil {
			return out.CreateInvite, nil
		}
		if !apiclient.IsUnreachable(err) {
			return Invite{}, err
		}
	}
	return Invite{}, err
}

// Tool is one tool's connection under a person's invite.
type Tool struct {
	ClientID     string `json:"clientId"`
	ConnectionID string `json:"connectionId"`
	OpenedAt     string `json:"openedAt"`
	// LastSeen is when the tool was last seen in its invite's workspace (FLMNT-SPEC-SRV-005, read from
	// FLMNT-SPEC-PRV-007). The door answers null when none is recorded, and --json leaves the key out (LSG-1).
	LastSeen *string `json:"lastSeen,omitempty"`
}

// Person is one invite: its sub is null until someone opens it (HELD-97).
type Person struct {
	Sub       *string `json:"sub"`
	InviteID  string  `json:"inviteId"`
	Workspace string  `json:"workspace"`
	Role      string  `json:"role"`
	Tools     []Tool  `json:"tools"`
}

// HostTool is one of this machine's own tools, in the workspace its connection names (PT-3 (a)).
type HostTool struct {
	ClientID     string  `json:"clientId"`
	ConnectionID string  `json:"connectionId"`
	Workspace    string  `json:"workspace"`
	OpenedAt     string  `json:"openedAt"`
	LastSeen     *string `json:"lastSeen,omitempty"`
}

// Connections is ListConnections' answer, grouped by person (HELD-99), with this machine's own tools apart.
type Connections struct {
	People []Person   `json:"people"`
	Host   []HostTool `json:"host"`
}

// ListConnections reads who is connected.
func (c *Client) ListConnections() (Connections, error) {
	var out struct {
		ListConnections Connections `json:"listConnections"`
	}
	if err := c.send(docListConnections, nil, &out); err != nil {
		return Connections{}, err
	}
	return out.ListConnections, nil
}

// Ack is an acknowledgement that mints nothing: 201 when the command appended, 200 when there was
// nothing to do (CD-4; HELD-92).
type Ack struct {
	Status int `json:"status"`
}

func withWorkspace(vars map[string]any, workspaceID string) map[string]any {
	if workspaceID != "" {
		vars["w"] = workspaceID
	}
	return vars
}

// ChangeRole changes a person's role; workspaceID is needed only when the sub holds invites in more than
// one workspace (INVITE_AMBIGUOUS, HELD-91).
func (c *Client) ChangeRole(sub, role, workspaceID string) (Ack, error) {
	var out struct {
		ChangeRole Ack `json:"changeRole"`
	}
	err := c.send(docChangeRole, withWorkspace(map[string]any{"s": sub, "r": role}, workspaceID), &out)
	return out.ChangeRole, err
}

// DeleteInvite ends a person: the invite, its code and every connection under it.
func (c *Client) DeleteInvite(sub, workspaceID string) (Ack, error) {
	var out struct {
		DeleteInvite Ack `json:"deleteInvite"`
	}
	err := c.send(docDeleteInvite, withWorkspace(map[string]any{"s": sub}, workspaceID), &out)
	return out.DeleteInvite, err
}

// DeleteConnection ends one tool's connection.
func (c *Client) DeleteConnection(sub, clientID, workspaceID string) (Ack, error) {
	var out struct {
		DeleteConnection Ack `json:"deleteConnection"`
	}
	err := c.send(docDeleteConnection, withWorkspace(map[string]any{"s": sub, "c": clientID}, workspaceID), &out)
	return out.DeleteConnection, err
}

// Absence is FLMNT-ADR-003 §4's absence, key for key: a read that found nothing, as data (CD-5). Its status
// is a word (the SDL's `status: String!`; the spec answers "not_found"), not an HTTP code.
type Absence struct {
	Status string `json:"status"`
	Detail string `json:"detail"`
}

// Parity is a rebuild's parity.
type Parity struct {
	OK          bool     `json:"ok"`
	Differences []string `json:"differences"`
}

// ParityResult is the parity of a workspace's latest finished rebuild.
type ParityResult struct {
	Workspace string `json:"workspace"`
	Parity    Parity `json:"parity"`
	At        string `json:"at"`
}

// RebuildProgress is how many entries a workspace's latest finished rebuild replayed.
type RebuildProgress struct {
	Workspace string `json:"workspace"`
	Replayed  int    `json:"replayed"`
	At        string `json:"at"`
}

// union decodes a read that can be absent: exactly one of answer or absence is set.
func union[T any](raw json.RawMessage, answerType string) (*T, *Absence, error) {
	var head struct {
		Typename string `json:"__typename"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return nil, nil, err
	}
	switch head.Typename {
	case answerType:
		var v T
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, nil, err
		}
		return &v, nil, nil
	case "Absence":
		var a Absence
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, nil, err
		}
		return nil, &a, nil
	default:
		return nil, nil, fmt.Errorf("the door answered %q, neither %s nor Absence", head.Typename, answerType)
	}
}

// ParityOf reads the parity of the workspace's latest finished rebuild, or its absence.
func (c *Client) ParityOf(workspaceID string) (*ParityResult, *Absence, error) {
	var out struct {
		ParityResult json.RawMessage `json:"parityResult"`
	}
	if err := c.send(docParityResult, map[string]any{"w": workspaceID}, &out); err != nil {
		return nil, nil, err
	}
	return union[ParityResult](out.ParityResult, "ParityResult")
}

// ProgressOf reads how many entries the workspace's latest finished rebuild replayed, or its absence.
func (c *Client) ProgressOf(workspaceID string) (*RebuildProgress, *Absence, error) {
	var out struct {
		RebuildProgress json.RawMessage `json:"rebuildProgress"`
	}
	if err := c.send(docRebuildProgress, map[string]any{"w": workspaceID}, &out); err != nil {
		return nil, nil, err
	}
	return union[RebuildProgress](out.RebuildProgress, "RebuildProgress")
}

// newIdempotencyKey mints a random (version 4) UUID.
func newIdempotencyKey() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("door: no randomness for an idempotency key: " + err.Error())
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// The Tunnel's two commands (FLMNT-SPEC-PRV-011, -012 through SRV-005's tunnel file): neither takes an
// argument (TN-1), and each answers its acknowledgement, 201 when it appended and 200 when the Tunnel
// already stood as asked (RC-3).
var docDeclareTunnel = register("declareTunnel", `mutation { declareTunnel { status } }`)

// DeclareTunnel declares the host's tunnel.
func (c *Client) DeclareTunnel() (Ack, error) {
	var out struct {
		DeclareTunnel Ack `json:"declareTunnel"`
	}
	err := c.send(docDeclareTunnel, nil, &out)
	return out.DeclareTunnel, err
}

var docWithdrawTunnel = register("withdrawTunnel", `mutation { withdrawTunnel { status } }`)

// WithdrawTunnel withdraws the host's tunnel.
func (c *Client) WithdrawTunnel() (Ack, error) {
	var out struct {
		WithdrawTunnel Ack `json:"withdrawTunnel"`
	}
	err := c.send(docWithdrawTunnel, nil, &out)
	return out.WithdrawTunnel, err
}
