// Package harness runs the local flmnt node: the baseline compose file with the checkout's override
// files stacked on it, every store's data kept on the host under the node's volumes path.
package harness

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mmmnt/flmnt-cli/v2/internal/home"
	"github.com/mmmnt/flmnt-cli/v2/internal/setup"
)

// VolumesPath is where every store keeps its data: the checkout's volumes_path, a leading ~ read as
// the home directory, else ~/.flmnt/volumes. One node holds every workspace, so it is the machine's.
func VolumesPath(pc *setup.ProjectConfig) (string, error) {
	if p := pc.VolumesPath; p != "" {
		if p == "~" || strings.HasPrefix(p, "~/") {
			h, err := os.UserHomeDir()
			if err != nil {
				return "", err
			}
			return filepath.Join(h, strings.TrimPrefix(p, "~")), nil
		}
		return p, nil
	}
	dir, err := home.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "volumes"), nil
}

// Baseline is flmnt's own harness compose file, the release's, cached under ~/.flmnt/harness.
func Baseline() (string, error) {
	dir, err := home.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "harness", "compose.yaml"), nil
}

// ComposeArgs is the docker argument list for one compose call: the baseline when it is there, then
// each of the checkout's compose files in order, then its env file, then args.
func ComposeArgs(projectDir string, pc *setup.ProjectConfig, args []string) ([]string, error) {
	out := []string{"compose"}
	baseline, err := Baseline()
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(baseline); err == nil {
		out = append(out, "-f", baseline)
	}
	for _, f := range pc.ComposeFiles {
		out = append(out, "-f", inProject(projectDir, f))
	}
	if len(out) == 1 {
		why := "the release " + PinnedRelease + " could not be cached"
		if PinnedRelease == "" {
			why = "this CLI build names no flmnt release to fetch one from"
		}
		return nil, fmt.Errorf("no harness to run: no baseline at %s (%s) and no compose_files in %s", baseline, why, setup.ProjectConfigFile)
	}
	if pc.EnvFile != "" {
		out = append(out, "--env-file", inProject(projectDir, pc.EnvFile))
	}
	return append(out, args...), nil
}

func inProject(projectDir, p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(projectDir, p)
}

// VerifyBaseline checks the cached baseline and every signed file beside it against flmnt's release key before anything
// runs, every time, so a file replaced on disk after it was fetched is caught (FLMNT-ADR-013 N4); with no baseline cached
// there is nothing to check.
func VerifyBaseline() error {
	baseline, err := Baseline()
	if err != nil {
		return err
	}
	if _, err := os.Stat(baseline); err != nil {
		return nil
	}
	for _, asset := range SignedAssets {
		if err := VerifyFile(filepath.Join(filepath.Dir(baseline), asset)); err != nil {
			return err
		}
	}
	return nil
}

// WriteRouterFiles copies the cached baseline's router.json and router.yaml, verified, to the volumes path's router/,
// where the router's service block mounts them read-only (FLMNT-ADR-013 R1), on every start; with no baseline cached a
// checkout's own compose files place them.
func WriteRouterFiles(volumes string) error {
	baseline, err := Baseline()
	if err != nil {
		return err
	}
	if _, err := os.Stat(baseline); err != nil {
		return nil
	}
	dir := filepath.Join(volumes, "router")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, name := range RouterFiles {
		body, err := os.ReadFile(filepath.Join(filepath.Dir(baseline), name))
		if err != nil {
			return err
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, body, 0o644); err != nil {
			return err
		}
		if err := os.Chmod(path, 0o644); err != nil {
			return err
		}
	}
	return nil
}
