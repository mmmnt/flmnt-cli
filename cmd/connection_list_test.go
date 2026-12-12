package cmd

import (
	"encoding/json"
	"strings"
	"testing"
)

const listTwoPeople = `{"data":{"listConnections":{"people":[{"sub":"local_5f1c9b2e-3d4a-4b6c-8e7f-9a0b1c2d3e4f","inviteId":"i1","workspace":"6f9619ff-8b86-4d11-b42d-00c04fc964ff","role":"write","tools":[{"clientId":"local_7a8b9c0d-1e2f-4a3b-8c4d-5e6f7a8b9c0d","connectionId":"c1","openedAt":"2026-11-26T10:00:00Z"}]},{"sub":null,"inviteId":"i2","workspace":"6f9619ff-8b86-4d11-b42d-00c04fc964ff","role":"read","tools":[]}]}}}`

func TestConnectionListPrintsOneBlockPerPersonAndOneRowPerTool(t *testing.T) {
	endpoint, _ := fakeRouter(t, listTwoPeople)
	out, stderr, err := runDoorVerb(t, "", "connection", "list", "--graphql-endpoint", endpoint)
	if err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	want := "local_5f1c9b2e-3d4a-4b6c-8e7f-9a0b1c2d3e4f  invite i1  workspace 6f9619ff-8b86-4d11-b42d-00c04fc964ff  role write\n" +
		"  local_7a8b9c0d-1e2f-4a3b-8c4d-5e6f7a8b9c0d  connection c1  opened 2026-11-26T10:00:00Z  last seen never\n" +
		"\n" +
		"(not opened)  invite i2  workspace 6f9619ff-8b86-4d11-b42d-00c04fc964ff  role read\n" +
		"  no tools connected\n"
	if out != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out, want)
	}
}

func TestConnectionListWithNobodySaysSo(t *testing.T) {
	endpoint, _ := fakeRouter(t, `{"data":{"listConnections":{"people":[]}}}`)
	out, _, err := runDoorVerb(t, "", "connection", "list", "--graphql-endpoint", endpoint)
	if err != nil || out != "No invites.\n" {
		t.Fatalf("%v: %q", err, out)
	}
}

func TestConnectionListJSONIsTheDoorsAnswer(t *testing.T) {
	endpoint, _ := fakeRouter(t, listTwoPeople)
	out, _, err := runDoorVerb(t, "", "connection", "list", "--json", "--graphql-endpoint", endpoint)
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		People []map[string]any `json:"people"`
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil || len(v.People) != 2 || v.People[1]["sub"] != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if !strings.Contains(out, `"connectionId": "c1"`) {
		t.Fatalf("tools missing: %s", out)
	}
}

// listLastSeen is the door's answer once a tool has been seen: one tool with a last seen and one the cache
// holds none for, which the door answers null because the document selects the field (LSG-1).
const listLastSeen = `{"data":{"listConnections":{"people":[{"sub":"local_5f1c9b2e-3d4a-4b6c-8e7f-9a0b1c2d3e4f","inviteId":"i1","workspace":"6f9619ff-8b86-4d11-b42d-00c04fc964ff","role":"write","tools":[{"clientId":"local_seen","connectionId":"c1","openedAt":"2026-11-26T10:00:00Z","lastSeen":"2026-11-28T09:30:00Z"},{"clientId":"local_unseen","connectionId":"c2","openedAt":"2026-11-27T11:00:00Z","lastSeen":null}]}]}}}`

func TestConnectionListAsksTheDoorForEachToolsLastSeen(t *testing.T) {
	endpoint, sent := fakeRouter(t, listLastSeen)
	if _, stderr, err := runDoorVerb(t, "", "connection", "list", "--graphql-endpoint", endpoint); err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	if len(*sent) != 1 || !strings.Contains((*sent)[0].Query, "openedAt lastSeen") {
		t.Fatalf("the document does not select lastSeen: %+v", *sent)
	}
}

func TestConnectionListShowsEachToolsLastSeenOrNever(t *testing.T) {
	endpoint, _ := fakeRouter(t, listLastSeen)
	out, stderr, err := runDoorVerb(t, "", "connection", "list", "--graphql-endpoint", endpoint)
	if err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	want := "local_5f1c9b2e-3d4a-4b6c-8e7f-9a0b1c2d3e4f  invite i1  workspace 6f9619ff-8b86-4d11-b42d-00c04fc964ff  role write\n" +
		"  local_seen  connection c1  opened 2026-11-26T10:00:00Z  last seen 2026-11-28T09:30:00Z\n" +
		"  local_unseen  connection c2  opened 2026-11-27T11:00:00Z  last seen never\n"
	if out != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out, want)
	}
}

func TestConnectionListJSONCarriesLastSeenAndLeavesItOutWhenNoneIsRecorded(t *testing.T) {
	endpoint, _ := fakeRouter(t, listLastSeen)
	out, stderr, err := runDoorVerb(t, "", "connection", "list", "--json", "--graphql-endpoint", endpoint)
	if err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	var v struct {
		People []struct {
			Tools []map[string]any `json:"tools"`
		} `json:"people"`
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil || len(v.People) != 1 || len(v.People[0].Tools) != 2 {
		t.Fatalf("%v: %s", err, out)
	}
	seen, unseen := v.People[0].Tools[0], v.People[0].Tools[1]
	if seen["lastSeen"] != "2026-11-28T09:30:00Z" {
		t.Fatalf("a seen tool's lastSeen: got %v in %s", seen["lastSeen"], out)
	}
	if _, present := unseen["lastSeen"]; present {
		t.Fatalf("a tool with no last seen carries no lastSeen key (LSG-1): %s", out)
	}
}

// listWithHost is the door's answer with this machine's own tools in their own block (PT-3 (a)): one seen, one not.
const listWithHost = `{"data":{"listConnections":{"people":[],"host":[{"clientId":"claude-code","connectionId":"h1","workspace":"6f9619ff-8b86-4d11-b42d-00c04fc964ff","openedAt":"2026-12-12T08:00:00Z","lastSeen":"2026-12-12T09:00:00Z"},{"clientId":"cursor","connectionId":"h2","workspace":"7a8b9c0d-1e2f-4a3b-8c4d-5e6f7a8b9c0d","openedAt":"2026-12-12T08:30:00Z","lastSeen":null}]}}}`

func TestConnectionListShowsThisMachinesToolsInTheirOwnBlockWithWorkspaceAndLastSeen(t *testing.T) {
	endpoint, sent := fakeRouter(t, listWithHost)
	out, stderr, err := runDoorVerb(t, "", "connection", "list", "--graphql-endpoint", endpoint)
	if err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	if len(*sent) != 1 || !strings.Contains((*sent)[0].Query, "host { clientId connectionId workspace openedAt lastSeen }") {
		t.Fatalf("the document does not select the host block: %+v", *sent)
	}
	want := "No invites.\n" +
		"\n" +
		"this machine\n" +
		"  claude-code  workspace 6f9619ff-8b86-4d11-b42d-00c04fc964ff  connection h1  opened 2026-12-12T08:00:00Z  last seen 2026-12-12T09:00:00Z\n" +
		"  cursor  workspace 7a8b9c0d-1e2f-4a3b-8c4d-5e6f7a8b9c0d  connection h2  opened 2026-12-12T08:30:00Z  last seen never\n"
	if out != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out, want)
	}
}
