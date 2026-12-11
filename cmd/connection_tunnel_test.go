package cmd

import (
	"strings"
	"testing"

	"github.com/mmmnt/flmnt-cli/v2/internal/door"
)

// The behaviours of `flmnt connection tunnel on|off` (TN-3, flmnt decision 44fe5834: the verb only issues
// declareTunnel or withdrawTunnel on core's subgraph, FLMNT-SPEC-SRV-005's tunnel file), one test each.

func TestTunnelOnDeclaresTheTunnelThroughDeclareTunnel(t *testing.T) {
	endpoint, got := fakeRouter(t, `{"data":{"declareTunnel":{"status":201}}}`)
	out, stderr, err := runDoorVerb(t, "", "connection", "tunnel", "on", "--graphql-endpoint", endpoint)
	if err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	if len(*got) != 1 || (*got)[0].Query != door.Documents()["declareTunnel"] || len((*got)[0].Variables) != 0 {
		t.Fatalf("sent: %+v", *got)
	}
	if !strings.HasPrefix(out, "Tunnel declared:") {
		t.Fatalf("%q", out)
	}
}

func TestTunnelOnWhileDeclaredSaysThereIsNothingToDo(t *testing.T) {
	endpoint, _ := fakeRouter(t, `{"data":{"declareTunnel":{"status":200}}}`)
	out, stderr, err := runDoorVerb(t, "", "connection", "tunnel", "on", "--graphql-endpoint", endpoint)
	if err != nil || out != "Nothing to do: the tunnel is already declared.\n" {
		t.Fatalf("%v: %q %s", err, out, stderr)
	}
}

func TestTunnelOffWithdrawsTheTunnelThroughWithdrawTunnel(t *testing.T) {
	endpoint, got := fakeRouter(t, `{"data":{"withdrawTunnel":{"status":201}}}`)
	out, stderr, err := runDoorVerb(t, "", "connection", "tunnel", "off", "--graphql-endpoint", endpoint)
	if err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	if len(*got) != 1 || (*got)[0].Query != door.Documents()["withdrawTunnel"] || len((*got)[0].Variables) != 0 {
		t.Fatalf("sent: %+v", *got)
	}
	if !strings.HasPrefix(out, "Tunnel withdrawn:") {
		t.Fatalf("%q", out)
	}
}

func TestTunnelOffWithNoTunnelDeclaredSaysThereIsNothingToDo(t *testing.T) {
	endpoint, _ := fakeRouter(t, `{"data":{"withdrawTunnel":{"status":200}}}`)
	out, stderr, err := runDoorVerb(t, "", "connection", "tunnel", "off", "--graphql-endpoint", endpoint)
	if err != nil || out != "Nothing to do: no tunnel is declared.\n" {
		t.Fatalf("%v: %q %s", err, out, stderr)
	}
}
