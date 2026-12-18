package setup

import (
	"errors"
	"os/exec"
)

// MCPJSONTracked says whether git tracks dir's .mcp.json. A guest's entry carries its connection's credential, so
// setup never writes one into a file the repository would share (GS-5, 4933b237). Outside a repository, or with
// no git, nothing is tracked.
func MCPJSONTracked(dir string) bool {
	return exec.Command("git", "-C", orDefault(dir, "."), "ls-files", "--error-unmatch", ".mcp.json").Run() == nil
}

// MCPJSONUnignored says whether dir is in a git repository where no ignore rule (.gitignore, .git/info/exclude or the
// global excludes file) covers .mcp.json. An entry that carries a credential there is one `git add .` from being
// committed; setup does not edit the person's ignore files, it says so. Outside a repository, or with no git, it is
// false.
func MCPJSONUnignored(dir string) bool {
	err := exec.Command("git", "-C", orDefault(dir, "."), "check-ignore", "-q", ".mcp.json").Run()
	var exit *exec.ExitError
	return errors.As(err, &exit) && exit.ExitCode() == 1
}
