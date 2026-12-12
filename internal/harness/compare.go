package harness

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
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
	return reasons, nil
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
