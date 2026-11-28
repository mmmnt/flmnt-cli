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
		"  local_7a8b9c0d-1e2f-4a3b-8c4d-5e6f7a8b9c0d  connection c1  opened 2026-11-26T10:00:00Z\n" +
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
