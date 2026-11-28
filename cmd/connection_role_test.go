package cmd

import (
	"errors"
	"strings"
	"testing"
)

func TestRoleOfASubChangesItDirectly(t *testing.T) {
	endpoint, got := fakeRouter(t, `{"data":{"changeRole":{"status":201}}}`)
	out, stderr, err := runDoorVerb(t, "", "connection", "role", "local_5f1c9b2e-3d4a-4b6c-8e7f-9a0b1c2d3e4f", "read", "--graphql-endpoint", endpoint)
	if err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	if !strings.Contains(out, "now holds read") || len(*got) != 1 {
		t.Fatalf("%q (%d sends)", out, len(*got))
	}
	v := (*got)[0].Variables
	if v["s"] != "local_5f1c9b2e-3d4a-4b6c-8e7f-9a0b1c2d3e4f" || v["r"] != "read" || v["w"] != nil {
		t.Fatalf("variables: %+v", v)
	}
}

func TestRoleByInviteIDResolvesTheSubAndItsWorkspaceThroughTheList(t *testing.T) {
	endpoint, got := fakeRouter(t, listTwoPeople, `{"data":{"changeRole":{"status":200}}}`)
	out, _, err := runDoorVerb(t, "", "connection", "role", "i1", "write", "--graphql-endpoint", endpoint)
	if err != nil || !strings.Contains(out, "Nothing to do") {
		t.Fatalf("%v: %q", err, out)
	}
	v := (*got)[1].Variables
	if v["s"] != "local_5f1c9b2e-3d4a-4b6c-8e7f-9a0b1c2d3e4f" || v["w"] != "6f9619ff-8b86-4d11-b42d-00c04fc964ff" {
		t.Fatalf("variables: %+v", v)
	}
}

func TestRoleWithWorkspaceResolvesItThroughTheLookup(t *testing.T) {
	endpoint, got := fakeRouter(t, lookupLabBook, `{"data":{"changeRole":{"status":201}}}`)
	if _, stderr, err := runDoorVerb(t, "", "connection", "role", "local_s", "write", "--workspace", "lab book", "--graphql-endpoint", endpoint); err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	if (*got)[1].Variables["w"] != "6f9619ff-8b86-4d11-b42d-00c04fc964ff" {
		t.Fatalf("variables: %+v", (*got)[1].Variables)
	}
}

func TestRoleRefusalPassesThrough(t *testing.T) {
	endpoint, _ := fakeRouter(t, `{"data":null,"errors":[{"message":"INVITE_AMBIGUOUS","extensions":{"code":"INVITE_AMBIGUOUS","detail":"the sub holds invites in two workspaces","remedy":"name one with --workspace","status":409,"context":"Provenance","details":{"workspaces":["a","b"]}}}]}`)
	_, stderr, err := runDoorVerb(t, "", "connection", "role", "local_s", "read", "--graphql-endpoint", endpoint)
	if !errors.Is(err, errReported) || stderr != "INVITE_AMBIGUOUS: the sub holds invites in two workspaces\nremedy: name one with --workspace\n" {
		t.Fatalf("%v: %q", err, stderr)
	}
}
