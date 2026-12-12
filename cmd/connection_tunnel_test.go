package cmd

import (
	"errors"
	"os"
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

func TestTunnelTakesOnlyOnOrOffAndSendsNothingOtherwise(t *testing.T) {
	for _, args := range [][]string{{}, {"maybe"}, {"ON"}, {"on", "off"}} {
		endpoint, got := fakeRouter(t, `{"data":{"declareTunnel":{"status":201}}}`)
		_, stderr, err := runDoorVerb(t, "", append(append([]string{"connection", "tunnel"}, args...), "--graphql-endpoint", endpoint)...)
		if !errors.Is(err, errReported) || stderr != "Error: say on or off: `flmnt connection tunnel on|off`\n" || len(*got) != 0 {
			t.Fatalf("%v: %v %q (%d sends)", args, err, stderr, len(*got))
		}
	}
}

func TestATunnelRefusalPassesThroughAndPrintsNothingOnStdout(t *testing.T) {
	endpoint, _ := fakeRouter(t, `{"data":null,"errors":[{"message":"CONNECTION_HOST_ONLY","extensions":{"code":"CONNECTION_HOST_ONLY","detail":"only the host declares the tunnel","remedy":"run it on the host, signed in with flmnt login --local","status":403,"context":"Provenance","details":{}}}]}`)
	out, stderr, err := runDoorVerb(t, "", "connection", "tunnel", "on", "--graphql-endpoint", endpoint)
	if !errors.Is(err, errReported) || out != "" || stderr != "CONNECTION_HOST_ONLY: only the host declares the tunnel\nremedy: run it on the host, signed in with flmnt login --local\n" {
		t.Fatalf("%v: %q %q", err, out, stderr)
	}
}

func TestTunnelJSONIsTheDoorsAcknowledgement(t *testing.T) {
	endpoint, _ := fakeRouter(t, `{"data":{"withdrawTunnel":{"status":200}}}`)
	out, stderr, err := runDoorVerb(t, "", "connection", "tunnel", "off", "--json", "--graphql-endpoint", endpoint)
	if err != nil || out != "{\n  \"status\": 200\n}\n" {
		t.Fatalf("%v: %q %s", err, out, stderr)
	}
}

func TestTunnelOnWritesNoFileOnThisMachine(t *testing.T) {
	endpoint, _ := fakeRouter(t, `{"data":{"declareTunnel":{"status":201}}}`)
	if _, stderr, err := runDoorVerb(t, "", "connection", "tunnel", "on", "--graphql-endpoint", endpoint); err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	cwd, _ := os.Getwd()
	if raw, err := os.ReadFile(".flmnt.json"); err != nil || string(raw) != `{"project_id":"`+doorProjectID+`"}` {
		t.Fatalf("the checkout's .flmnt.json changed: %q (%v)", raw, err)
	}
	_ = os.Remove(".flmnt.json")
	for _, dir := range []string{cwd, os.Getenv("HOME")} {
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 0 {
			t.Fatalf("%s holds %v (%v): `flmnt setup` is the one writer of a tool's url (TN-3)", dir, entries, err)
		}
	}
}

func TestTunnelWithNoFlmntAnsweringSaysNotConnected(t *testing.T) {
	_, stderr, err := runDoorVerb(t, "", "connection", "tunnel", "off", "--graphql-endpoint", "http://127.0.0.1:1/graphql")
	if !errors.Is(err, errReported) || !strings.HasPrefix(stderr, "FLMNT_NOT_CONNECTED: no flmnt answered on this machine") {
		t.Fatalf("%v: %s", err, stderr)
	}
}
