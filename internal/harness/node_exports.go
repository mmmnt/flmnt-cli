package harness

import (
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"strings"
)

// DockerOutput runs one docker call and answers what it printed; a test replaces it, so no test reaches Docker.
var DockerOutput = func(args ...string) ([]byte, error) {
	c := exec.Command("docker", args...)
	var stderr strings.Builder
	c.Stderr = &stderr
	out, err := c.Output()
	if err != nil {
		return nil, fmt.Errorf("docker %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// ErrNoExportsBind: no running core binds an exports folder, so the node has nowhere to write an archive: it is not
// running, or a release older than the exports folder started it.
var ErrNoExportsBind = errors.New("no running flmnt-core binds an exports folder")

// NodeExportsFolder is the host folder the running core binds at its exports directory, read back from Docker (XP-2
// (a), flmnt decision ac216ce8; FLMNT-ADR-013 amendment of 2026-12-17, X5): the node's folder, which may differ from the
// one this checkout declares when another checkout ran `local up` last. One node per machine runs one core.
func NodeExportsFolder() (string, error) {
	ids, err := DockerOutput("ps", "-q", "--filter", "label=com.docker.compose.service="+ExportsService)
	if err != nil {
		return "", err
	}
	sources := map[string]bool{}
	for _, id := range strings.Fields(string(ids)) {
		raw, err := DockerOutput("inspect", "--format", "{{json .Mounts}}", id)
		if err != nil {
			return "", err
		}
		var mounts []struct {
			Type        string `json:"Type"`
			Source      string `json:"Source"`
			Destination string `json:"Destination"`
		}
		if err := json.Unmarshal(raw, &mounts); err != nil {
			return "", fmt.Errorf("docker inspect answered mounts that are not json for %s: %w", id, err)
		}
		for _, m := range mounts {
			if m.Type == "bind" && m.Destination == ExportsTarget {
				sources[m.Source] = true
			}
		}
	}
	switch len(sources) {
	case 0:
		return "", ErrNoExportsBind
	case 1:
		for s := range sources {
			return s, nil
		}
	}
	all := make([]string, 0, len(sources))
	for s := range sources {
		all = append(all, s)
	}
	sort.Strings(all)
	return "", fmt.Errorf("more than one running flmnt-core binds an exports folder (%s); one node runs one core", strings.Join(all, ", "))
}
