package door

import "testing"

// openHostConnection (FLMNT-SPEC-SRV-005 subgraph_host_tools.feat, rank 183): the tool is named, never its client id,
// and the per-tool host credential comes back once.
func TestOpenHostConnectionNamesTheToolAndAnswersTheCredentialOnce(t *testing.T) {
	c, got := fakeDoor(t, `{"data":{"openHostConnection":{"status":201,"connectionId":"bdd73226-2feb-4e95-a8ef-e333b266f103","token":"tool-credential"}}}`)
	opened, err := c.OpenHostConnection("claude-code", "6f9619ff-8b86-4d11-b42d-00c04fc964ff")
	if err != nil {
		t.Fatal(err)
	}
	if opened.Status != 201 || opened.ConnectionID != "bdd73226-2feb-4e95-a8ef-e333b266f103" || opened.Token != "tool-credential" {
		t.Fatalf("answer: %+v", opened)
	}
	v := (*got)[0].Variables
	if v["t"] != "claude-code" || v["w"] != "6f9619ff-8b86-4d11-b42d-00c04fc964ff" || len(v) != 2 {
		t.Fatalf("variables: %+v", v)
	}
}
