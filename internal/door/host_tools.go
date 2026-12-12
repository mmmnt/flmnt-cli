package door

// The host's tools (FLMNT-SPEC-SRV-005 subgraph_host_tools.feat, rank 183; FLMNT-SPEC-PRV-016): host setup opens one
// per-tool host credential for each tool it configures, in the checkout's workspace. The tool is named, never its
// client id: core derives that from the node's local identity and the tool's name (183-1).
var docOpenHostConnection = register("openHostConnection",
	`mutation ($t: String!, $w: ID!) { openHostConnection(tool: $t, workspace: $w) { status connectionId token } }`)

// HostConnection is openHostConnection's acknowledgement: the credential's id and the credential, given out once.
type HostConnection struct {
	Status       int    `json:"status"`
	ConnectionID string `json:"connectionId"`
	Token        string `json:"token"`
}

// OpenHostConnection opens the per-tool host credential for tool in workspaceID; a live one for the same tool and
// workspace is replaced (CQ-16).
func (c *Client) OpenHostConnection(tool, workspaceID string) (HostConnection, error) {
	var out struct {
		OpenHostConnection HostConnection `json:"openHostConnection"`
	}
	err := c.send(docOpenHostConnection, map[string]any{"t": tool, "w": workspaceID}, &out)
	return out.OpenHostConnection, err
}
