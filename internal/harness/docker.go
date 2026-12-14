package harness

import (
	"fmt"
	"strconv"
	"strings"
)

// MinDockerEngine is the oldest Docker Engine that runs the baseline: the workflow engine's health check mounts the
// admin-tools image into the engine read-only (a compose image mount), which Docker Engine 28 added (FLMNT-ADR-013
// amendment of 2026-12-13, as built).
const MinDockerEngine = 28

// RequireDockerEngine refuses a daemon version, as `docker version --format {{.Server.Version}}` prints it, older than
// MinDockerEngine, or one it cannot read.
func RequireDockerEngine(version string) error {
	version = strings.TrimSpace(version)
	major, err := strconv.Atoi(strings.SplitN(version, ".", 2)[0])
	if err != nil {
		return fmt.Errorf("local up cannot read the Docker Engine version %q; it needs Docker Engine %d or later", version, MinDockerEngine)
	}
	if major < MinDockerEngine {
		return fmt.Errorf("local up needs Docker Engine %d or later and this daemon is %s: the workflow engine's health check mounts an image, which older engines cannot (FLMNT-ADR-013 amendment of 2026-12-13); update Docker and run it again", MinDockerEngine, version)
	}
	return nil
}
