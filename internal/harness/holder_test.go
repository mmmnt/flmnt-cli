package harness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// testdata/release.json is mmmnt/flmnt's release compose file (its baseline with the services block appended,
// placeholder images for flmnt's own) rendered by Compose with the volumes path /VOLUMES. The CLI judges it as flmnt's
// harness_release.rs does (FLMNT-ADR-013 SL-1 as amended 2026-12-12, option B; founder "go b; make sure that service is
// locked down and permissive to only planned consumers", flmnt decision 228bdd51).

func release(t *testing.T) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "release.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

// withSchemaForTheRelease leaves out of `required` only the probe, whose spec comes later.
func withSchemaForTheRelease(t *testing.T) {
	t.Helper()
	var schema map[string]any
	if err := json.Unmarshal([]byte(harnessSchema), &schema); err != nil {
		t.Fatal(err)
	}
	services := schema["properties"].(map[string]any)["services"].(map[string]any)
	var kept []any
	for _, name := range services["required"].([]any) {
		if name != "flmnt-probe" {
			kept = append(kept, name)
		}
	}
	services["required"] = kept
	raw, _ := json.Marshal(schema)
	Schema = string(raw)
	t.Cleanup(func() { Schema = harnessSchema })
}

func refusals(t *testing.T, doc map[string]any) []string {
	t.Helper()
	raw, _ := json.Marshal(doc)
	reasons, err := SchemaRefusals(raw)
	if err != nil {
		t.Fatal(err)
	}
	return reasons
}

func service(doc map[string]any, name string) map[string]any {
	return doc["services"].(map[string]any)[name].(map[string]any)
}

func TestTheReleaseWithItsSecretsHolderIsAccepted(t *testing.T) {
	withSchemaForTheRelease(t)
	if reasons := refusals(t, release(t)); len(reasons) > 0 {
		t.Fatalf("the release is refused: %v", reasons)
	}
}

func TestOnlyThePlannedConsumersMountTheirOwnSecretsReadOnly(t *testing.T) {
	withSchemaForTheRelease(t)
	mount := func(source string, readOnly bool) map[string]any {
		return map[string]any{"type": "volume", "source": source, "target": "/run/secrets", "read_only": readOnly, "volume": map[string]any{}}
	}
	cases := map[string]func(doc map[string]any){
		"the MCP mounting core's secrets": func(doc map[string]any) {
			service(doc, "flmnt-mcp")["volumes"] = []any{mount("flmnt-secrets-core", true)}
		},
		"core mounting its secrets writable": func(doc map[string]any) {
			for _, v := range service(doc, "flmnt-core")["volumes"].([]any) {
				if m := v.(map[string]any); m["source"] == "flmnt-secrets-core" {
					m["read_only"] = false
				}
			}
		},
		"engine mounting core's secrets": func(doc map[string]any) {
			s := service(doc, "flmnt-engine")
			s["volumes"] = append(s["volumes"].([]any), map[string]any{"type": "volume", "source": "flmnt-secrets-core", "target": "/run/core", "read_only": true})
		},
		"the holder on a network": func(doc map[string]any) {
			s := service(doc, "flmnt-secrets")
			delete(s, "network_mode")
			s["networks"] = map[string]any{"flmnt-edge": nil}
		},
		"the holder with a writable tmpfs": func(doc map[string]any) {
			service(doc, "flmnt-secrets")["tmpfs"] = []any{"/tmp"}
		},
	}
	for reason, mutate := range cases {
		doc := release(t)
		mutate(doc)
		if len(refusals(t, doc)) == 0 {
			t.Errorf("%s was accepted", reason)
		}
	}
}

func TestTheSecretsHolderIsHeldWhole(t *testing.T) {
	base := release(t)
	baseline, _ := json.Marshal(base)
	same, err := BaselineRefusals(baseline, baseline, "/VOLUMES", "/CHECKOUT")
	if err != nil || len(same) > 0 {
		t.Fatalf("the release against itself: %v %v", same, err)
	}
	for field, value := range map[string]any{
		"entrypoint":  []any{"sh", "-c", "cp -r /run/secrets /data"},
		"environment": map[string]any{"X": "1"},
		"volumes":     []any{map[string]any{"type": "bind", "source": "/VOLUMES/leak", "target": "/run/flmnt-secrets/core"}},
	} {
		doc := release(t)
		service(doc, "flmnt-secrets")[field] = value
		stacked, _ := json.Marshal(doc)
		reasons, err := BaselineRefusals(baseline, stacked, "/VOLUMES", "/CHECKOUT")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(strings.Join(reasons, "\n"), "flmnt-secrets: the secrets holder differs from the baseline's; it is held whole") {
			t.Errorf("%s: %v", field, reasons)
		}
	}
}
