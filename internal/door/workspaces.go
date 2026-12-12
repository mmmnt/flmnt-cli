package door

// The workspace registry's commands at the door (FLMNT-SPEC-SRV-005 subgraph_workspaces.feat, rank 184, FW-1 to FW-3)
// and its list (FLMNT-SPEC-WSP-004): host acts, sent under a node-level token on a fresh node, which names no
// workspace (FW-2).
var (
	docRegisterWorkspace = register("registerWorkspace",
		`mutation ($n: String!) { registerWorkspace(name: $n) { status id } }`)
	docRenameWorkspace = register("renameWorkspace",
		`mutation ($id: ID!, $n: String!) { renameWorkspace(workspaceId: $id, name: $n) { status } }`)
	docDeleteWorkspace = register("deleteWorkspace",
		`mutation ($id: ID!) { deleteWorkspace(workspaceId: $id) { status } }`)
	docListWorkspaces = register("listWorkspaces",
		`query { listWorkspaces { workspaces { id name by at } } }`)
)

// Registered is registerWorkspace's acknowledgement: the id core minted.
type Registered struct {
	Status int     `json:"status"`
	ID     *string `json:"id"`
}

// RegisterWorkspace registers a workspace named name, its id minted by core.
func (c *Client) RegisterWorkspace(name string) (Registered, error) {
	var out struct {
		RegisterWorkspace Registered `json:"registerWorkspace"`
	}
	err := c.send(docRegisterWorkspace, map[string]any{"n": name}, &out)
	return out.RegisterWorkspace, err
}

// RenameWorkspace renames the live workspace id to name.
func (c *Client) RenameWorkspace(id, name string) (Ack, error) {
	var out struct {
		RenameWorkspace Ack `json:"renameWorkspace"`
	}
	err := c.send(docRenameWorkspace, map[string]any{"id": id, "n": name}, &out)
	return out.RenameWorkspace, err
}

// DeleteWorkspace starts the deletion of the workspace id: 201 when it starts, 200 when it had.
func (c *Client) DeleteWorkspace(id string) (Ack, error) {
	var out struct {
		DeleteWorkspace Ack `json:"deleteWorkspace"`
	}
	err := c.send(docDeleteWorkspace, map[string]any{"id": id}, &out)
	return out.DeleteWorkspace, err
}

// ListWorkspaces lists the live workspaces, oldest first.
func (c *Client) ListWorkspaces() ([]Workspace, error) {
	var out struct {
		ListWorkspaces struct {
			Workspaces []Workspace `json:"workspaces"`
		} `json:"listWorkspaces"`
	}
	err := c.send(docListWorkspaces, nil, &out)
	return out.ListWorkspaces.Workspaces, err
}
