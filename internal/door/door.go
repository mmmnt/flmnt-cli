// Package door is the CLI's client of flmnt's door: core's GraphQL subgraph, federated by the router on
// this machine's loopback (FLMNT-SPEC-SRV-005, served by FLMNT-SCAF-24). Each verb sends one operation and
// reads one of three answers: a mutation's acknowledgement with its status (CD-4), a read's answer or its
// Absence (CD-5), or a refusal passed through with its ADR-003 extensions (*apiclient.Refusal).
//
// The door is reached on loopback only. The client carries the token it is built with: the CLI passes the
// harness token `flmnt login --local` stored, which the router the door is federated behind requires
// (QRM-ADR-015; the founder, 2026-11-28, "CLI sends loopback token again", flmnt 78e9695d). Built with
// no token, it sends no Authorization header.
package door

import (
	"errors"
	"fmt"
	"sort"

	"github.com/mmmnt/flmnt-cli/v2/internal/apiclient"
	"github.com/mmmnt/flmnt-cli/v2/internal/httpx"
)

// DefaultEndpoint is where the composition publishes the router (FLMNT-SCAF-24: 127.0.0.1:4000).
const DefaultEndpoint = "http://127.0.0.1:4000/graphql"

// ErrNotLoopback refuses a door endpoint off this machine before anything is sent: the router is loopback
// only (PRD §6.4), and only the host manages connections, from the CLI on the machine (§7.5 invariant 7).
var ErrNotLoopback = errors.New("not a loopback endpoint")

// NotLoopbackError names the endpoint ErrNotLoopback refused.
type NotLoopbackError struct{ Endpoint string }

func (e *NotLoopbackError) Error() string {
	return fmt.Sprintf("%s is not on this machine: flmnt's door is reached on loopback only (127.0.0.1, localhost or ::1)", e.Endpoint)
}

func (e *NotLoopbackError) Unwrap() error { return ErrNotLoopback }

// Client sends the door's operations.
type Client struct {
	Endpoint string
	gql      *apiclient.Client
	newKey   func() string
	auth     *Auth
}

// New builds a client for endpoint, refusing one that is not loopback before anything is sent. token is
// the bearer every operation carries; "" sends no Authorization header.
func New(endpoint, token string) (*Client, error) {
	if !httpx.IsLoopback(endpoint) {
		return nil, &NotLoopbackError{Endpoint: endpoint}
	}
	return &Client{Endpoint: endpoint, gql: apiclient.New(endpoint, token), newKey: newIdempotencyKey}, nil
}

// documents holds every GraphQL document the door client sends, by operation. A verb sends only a
// registered document, and the contract test sweeps this registry against the door's committed SDL.
var documents = map[string]string{}

func register(name, document string) string {
	if _, dup := documents[name]; dup {
		panic("door: document registered twice: " + name)
	}
	documents[name] = document
	return document
}

// Documents returns every registered document, keyed by name, for the contract test's sweep.
func Documents() map[string]string {
	out := make(map[string]string, len(documents))
	for k, v := range documents {
		out[k] = v
	}
	return out
}

// DocumentNames lists the registered documents in a stable order.
func DocumentNames() []string {
	names := make([]string, 0, len(documents))
	for k := range documents {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

func (c *Client) send(document string, variables map[string]any, out any) error {
	if c.auth != nil {
		token, err := c.issueToken()
		if err != nil {
			return err
		}
		return apiclient.New(c.Endpoint, token).Query(document, variables, out)
	}
	return c.gql.Query(document, variables, out)
}
