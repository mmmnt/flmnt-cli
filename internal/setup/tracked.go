package setup

import (
	"os/exec"
)

// MCPJSONTracked says whether git tracks dir's .mcp.json. A guest's entry carries its connection's credential, so
// setup never writes one into a file the repository would share (GS-5, 4933b237). Outside a repository, or with
// no git, nothing is tracked.
func MCPJSONTracked(dir string) bool {
	return exec.Command("git", "-C", orDefault(dir, "."), "ls-files", "--error-unmatch", ".mcp.json").Run() == nil
}
