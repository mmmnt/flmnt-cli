package harness

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every rendering under testdata/stacks is mmmnt/flmnt's tests/stacks fixture (FLMNT-SEC-16) stacked on its compose.yaml
// and rendered by Compose itself, with the volumes path /VOLUMES and the checkout /CHECKOUT; baseline.json is the
// baseline alone. The CLI judges each as flmnt's harness job does: one named accepted-* passes the schema and the
// comparison with the baseline, one named refused-* fails one, and any other name fails the test.
func TestEveryFixtureStackIsJudgedAsItsNameSays(t *testing.T) {
	withSchemaForTheBaselinesStores(t)
	baseline, err := os.ReadFile(filepath.Join("testdata", "stacks", "baseline.json"))
	if err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join("testdata", "stacks", "*.json"))
	accepted, refused := 0, 0
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".json")
		if name == "baseline" {
			continue
		}
		stacked, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		reasons, err := SchemaRefusals(stacked)
		if err != nil {
			t.Fatal(err)
		}
		held, err := BaselineRefusals(baseline, stacked, "/VOLUMES", "/EXPORTS", "/CHECKOUT")
		if err != nil {
			t.Fatal(err)
		}
		reasons = append(reasons, held...)
		switch {
		case strings.HasPrefix(name, "accepted-"):
			accepted++
			if len(reasons) > 0 {
				t.Errorf("%s was refused: %v", name, reasons)
			}
		case strings.HasPrefix(name, "refused-"):
			refused++
			if len(reasons) == 0 {
				t.Errorf("%s was accepted", name)
			}
		default:
			t.Errorf("%s: a fixture stack is named accepted-* or refused-*", name)
		}
	}
	if accepted < 1 || refused < 1 {
		t.Fatalf("%d accepted, %d refused: the sweep judged nothing", accepted, refused)
	}
}

// withSchemaForTheBaselinesStores leaves out of `required` the services the baseline does not hold yet, as flmnt's own
// test does while flmnt's release adds them (FLMNT-SCAF-17).
func withSchemaForTheBaselinesStores(t *testing.T) {
	t.Helper()
	var schema map[string]any
	if err := json.NewDecoder(bytes.NewReader([]byte(harnessSchema))).Decode(&schema); err != nil {
		t.Fatal(err)
	}
	services := schema["properties"].(map[string]any)["services"].(map[string]any)
	var kept []any
	for _, name := range services["required"].([]any) {
		switch name {
		case "flmnt-core", "flmnt-engine", "flmnt-probe", "flmnt-mcp", "flmnt-router", "flmnt-router-guard", "flmnt-secrets":
		default:
			kept = append(kept, name)
		}
	}
	services["required"] = kept
	raw, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	Schema = string(raw)
	t.Cleanup(func() { Schema = releasedSchema(harnessSchema) })
}
