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

// BaselineRefusals are N5's reasons harness.schema.json cannot judge, found by comparing the stacked rendering with the
// baseline's, both as `docker compose config --format json` gives them (FLMNT-HELD-43; flmnt decision 416fb566). It
// mirrors mmmnt/flmnt's xtask::stack::compare; none means the comparison accepts the stack.
func BaselineRefusals(baseline, stacked []byte, volumes, checkout string) ([]string, error) {
	var base, stack rendering
	if err := json.Unmarshal(baseline, &base); err != nil {
		return nil, fmt.Errorf("the rendered baseline is not json: %w", err)
	}
	if err := json.Unmarshal(stacked, &stack); err != nil {
		return nil, fmt.Errorf("the rendered stack is not json: %w", err)
	}
	var reasons []string
	for _, name := range sortedKeys(base.Services) {
		service, ok := stack.Services[name]
		if !ok {
			reasons = append(reasons, fmt.Sprintf("the baseline service %s is absent from the stack", name))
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
			if !inside(source, volumes, checkout) {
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
			if file, ok := tops[name]["file"].(string); ok && !inside(file, volumes, checkout) {
				reasons = append(reasons, fmt.Sprintf("%s %s: its file %s is outside the volumes path and the checkout", kind, name, file))
			}
		}
	}
	return reasons, nil
}

// inside is lexical: an absolute path with no ".." that lies under one of the two roots, component by component.
func inside(path, volumes, checkout string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	for _, part := range strings.Split(path, string(filepath.Separator)) {
		if part == ".." {
			return false
		}
	}
	return under(path, volumes) || under(path, checkout)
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
