package door

import "testing"

// registerWorkspace (FLMNT-SPEC-SRV-005 subgraph_workspaces.feat, rank 184, FW-1): the id comes back when core minted
// it, and no id is sent unless the caller chose one.
func TestRegisterWorkspaceAnswersTheMintedID(t *testing.T) {
	c, got := fakeDoor(t, `{"data":{"registerWorkspace":{"status":201,"id":"6f9619ff-8b86-4d11-b42d-00c04fc964ff"}}}`)
	ws, err := c.RegisterWorkspace("field notes")
	if err != nil {
		t.Fatal(err)
	}
	if ws.Status != 201 || ws.ID == nil || *ws.ID != "6f9619ff-8b86-4d11-b42d-00c04fc964ff" {
		t.Fatalf("answer: %+v", ws)
	}
	if v := (*got)[0].Variables; v["n"] != "field notes" || len(v) != 1 {
		t.Fatalf("variables: %+v", v)
	}
}

// renameWorkspace and deleteWorkspace (FW-3) answer their acknowledgement's status.
func TestRenameAndDeleteWorkspaceAnswerTheirStatus(t *testing.T) {
	c, got := fakeDoor(t, `{"data":{"renameWorkspace":{"status":201}}}`, `{"data":{"deleteWorkspace":{"status":200}}}`)
	renamed, err := c.RenameWorkspace("6f9619ff-8b86-4d11-b42d-00c04fc964ff", "research notes")
	if err != nil || renamed.Status != 201 {
		t.Fatalf("rename: %+v %v", renamed, err)
	}
	deleted, err := c.DeleteWorkspace("6f9619ff-8b86-4d11-b42d-00c04fc964ff")
	if err != nil || deleted.Status != 200 {
		t.Fatalf("delete: %+v %v", deleted, err)
	}
	if (*got)[0].Variables["id"] != "6f9619ff-8b86-4d11-b42d-00c04fc964ff" || (*got)[0].Variables["n"] != "research notes" || (*got)[1].Variables["id"] != "6f9619ff-8b86-4d11-b42d-00c04fc964ff" {
		t.Fatalf("variables: %+v %+v", (*got)[0].Variables, (*got)[1].Variables)
	}
}

// listWorkspaces (FLMNT-SPEC-WSP-004) lists the live workspaces, oldest first.
func TestListWorkspacesAnswersTheLiveWorkspaces(t *testing.T) {
	c, _ := fakeDoor(t, `{"data":{"listWorkspaces":{"workspaces":[{"id":"6f9619ff-8b86-4d11-b42d-00c04fc964ff","name":"field notes","by":"local_a","at":"2026-11-01T00:00:00.000Z"}]}}}`)
	list, err := c.ListWorkspaces()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Name != "field notes" {
		t.Fatalf("answer: %+v", list)
	}
}
