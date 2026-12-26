package harness

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
)

// heldFields are the fields of a baseline service a stack may not change: FLMNT-ADR-013 N5's image, networks, secrets
// and published ports, and the four of P3's hardening. mmmnt/flmnt's xtask::stack holds the same list.
var heldFields = []string{"image", "networks", "secrets", "ports", "user", "read_only", "cap_drop", "security_opt"}

// holder is the secrets holder, which a stack may not change in any field: it is handed every secret core and engine
// read, so its command, its mounts and its health check are as much the baseline's as its image (FLMNT-ADR-013 SL-1 as
// amended 2026-12-12, option B; founder "go b; make sure that service is locked down and permissive to only planned
// consumers", flmnt decision 228bdd51). mmmnt/flmnt's xtask::stack::HOLDER is the same service.
const holder = "flmnt-secrets"

// BaselineRefusals are N5's reasons harness.schema.json cannot judge, found by comparing the stacked rendering with the
// baseline's, both as `docker compose config --format json` gives them (FLMNT-HELD-43; flmnt decision 416fb566). It
// mirrors mmmnt/flmnt's xtask::stack::compare; none means the comparison accepts the stack. Host paths are judged against three
// roots (FLMNT-ADR-013 amendment of 2026-12-17, X4; XP-4, flmnt decision 6a6be10d): the volumes path, the exports folder
// and the checkout; only core's mount at its exports directory may lie under the exports folder, no other bind may hold
// it, and the exports folder and the volumes path may not overlap.
func BaselineRefusals(baseline, stacked []byte, volumes, exports, checkout string) ([]string, error) {
	var base, stack rendering
	if err := json.Unmarshal(baseline, &base); err != nil {
		return nil, fmt.Errorf("the rendered baseline is not json: %w", err)
	}
	if err := json.Unmarshal(stacked, &stack); err != nil {
		return nil, fmt.Errorf("the rendered stack is not json: %w", err)
	}
	var reasons []string
	// X4 (XP-4, bound 5 (a)): the exports folder holds archives alone and the volumes path the stores' data alone, so
	// neither may contain the other. The refusal names both ways out; nothing is moved to make them fit.
	if under(exports, volumes) || under(volumes, exports) {
		reasons = append(reasons, fmt.Sprintf("the exports folder %s and the volumes path %s overlap; the volumes path holds the stores' data alone: "+
			"declare a volumes_path that does not contain the exports folder (the default ~/.flmnt/volumes), or an exports_path outside the volumes path", exports, volumes))
	}
	for _, name := range sortedKeys(base.Services) {
		service, ok := stack.Services[name]
		if !ok {
			reasons = append(reasons, fmt.Sprintf("the baseline service %s is absent from the stack", name))
			continue
		}
		if name == holder {
			if !reflect.DeepEqual(base.Services[name], service) {
				reasons = append(reasons, fmt.Sprintf("%s: the secrets holder differs from the baseline's; it is held whole", name))
			}
			continue
		}
		for _, field := range heldFields {
			if !reflect.DeepEqual(base.Services[name][field], service[field]) {
				reasons = append(reasons, fmt.Sprintf("%s: its %s differs from the baseline's", name, field))
			}
		}
	}
	for _, name := range sortedKeys(stack.Services) {
		volumesOf, _ := stack.Services[name]["volumes"].([]any)
		for _, v := range volumesOf {
			volume, _ := v.(map[string]any)
			if volume["type"] != "bind" {
				continue
			}
			source, _ := volume["source"].(string)
			target, _ := volume["target"].(string)
			switch {
			case lexical(source) && under(source, exports):
				// X4: under the exports folder, core's own mount at its exports directory alone
				if name != ExportsService || target != ExportsTarget {
					reasons = append(reasons, fmt.Sprintf("%s: it mounts the exports folder %s at %s; only core does, at %s", name, exports, target, ExportsTarget))
				}
			case lexical(source) && under(exports, source):
				// X4: a bind holding the exports folder reads every archive, wherever the folder is
				reasons = append(reasons, fmt.Sprintf("%s: it mounts the host path %s, which holds the exports folder %s; only core mounts the exports folder", name, source, exports))
			case !inside(source, volumes, checkout):
				reasons = append(reasons, fmt.Sprintf("%s: it mounts the host path %s, outside the volumes path and the checkout", name, source))
			}
		}
	}
	for _, kind := range []string{"secrets", "configs"} {
		tops := stack.Secrets
		if kind == "configs" {
			tops = stack.Configs
		}
		for _, name := range sortedKeys(tops) {
			if file, ok := tops[name]["file"].(string); ok && (!inside(file, volumes, checkout) || under(file, exports) || under(exports, file)) {
				reasons = append(reasons, fmt.Sprintf("%s %s: its file %s is outside the volumes path and the checkout, or within the exports folder", kind, name, file))
			}
		}
	}
	return reasons, nil
}

// lexical: an absolute path with no "..".
func lexical(path string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	for _, part := range strings.Split(path, string(filepath.Separator)) {
		if part == ".." {
			return false
		}
	}
	return true
}

// inside is lexical: an absolute path with no ".." that lies under the volumes path or the checkout, component by
// component.
func inside(path, volumes, checkout string) bool {
	return lexical(path) && (under(path, volumes) || under(path, checkout))
}

func under(path, root string) bool {
	if root == "" {
		return false
	}
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(path))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

type rendering struct {
	Services map[string]map[string]any `json:"services"`
	Secrets  map[string]map[string]any `json:"secrets"`
	Configs  map[string]map[string]any `json:"configs"`
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
