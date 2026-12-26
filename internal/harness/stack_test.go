package harness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every rendering under testdata/stacks is mmmnt/flmnt's tests/stacks fixture (FLMNT-SEC-16) stacked on the pinned
// release's compose.yaml, the base `flmnt local up` stacks a checkout's files on, and rendered by Compose itself
// (scripts/render-fixture-stacks.sh), with the checkout /CHECKOUT and the roots under the home /HOME:
// ~/.flmnt/volumes and ~/.flmnt/exports, or the fixture's own x-flmnt-roots, which Compose keeps in its rendering.
// baseline.json is the release alone under the default roots, and baseline-<fixture>.json under the roots a fixture
// declares. The CLI judges each as flmnt's harness_definition.rs does: one named accepted-* passes the schema and the
// comparison with the release, one named refused-* fails one, and any other name fails the test.
func TestEveryFixtureStackIsJudgedAsItsNameSays(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join("testdata", "stacks", "*.json"))
	accepted, refused := 0, 0
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".json")
		if name == "baseline" || strings.HasPrefix(name, "baseline-") {
			continue
		}
		reasons := judgeFixture(t, name)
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

// FLMNT-SCAF-38 (FLMNT-ADR-013 amendment of 2026-12-17, X4): each exports fixture is refused for its own reason, the
// schema's or the comparison's, and the default is accepted by both, as flmnt's
// each_exports_fixture_is_judged_for_its_own_reason holds them.
func TestEachExportsFixtureIsJudgedForItsOwnReason(t *testing.T) {
	for _, c := range []struct {
		name     string
		schemaOK bool
		reason   string
	}{
		{"accepted-exports-default", true, ""},
		{"refused-volumes-contain-exports", true, "overlap"},
		{"refused-exports-inside-volumes", true, "overlap"},
		{"refused-exports-bind-other-service", true, "extra: it mounts the exports folder"},
		{"refused-core-exports-read-only", false, ""},
		{"refused-core-exports-missing", false, ""},
	} {
		stacked := fixture(t, c.name)
		schema, err := SchemaRefusals(stacked)
		if err != nil {
			t.Fatal(err)
		}
		if (len(schema) == 0) != c.schemaOK {
			t.Errorf("%s: the schema: %v", c.name, schema)
		}
		volumes, exports := fixtureRoots(t, stacked)
		held, err := BaselineRefusals(fixtureBaseline(t, c.name), stacked, volumes, exports, "/CHECKOUT")
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case c.reason == "" && len(held) != 0:
			t.Errorf("%s: %v", c.name, held)
		case c.reason != "" && (len(held) != 1 || !strings.Contains(held[0], c.reason)):
			t.Errorf("%s: %v", c.name, held)
		}
	}
}

// judgeFixture is every reason the schema and the comparison with the release give the named fixture stack.
func judgeFixture(t *testing.T, name string) []string {
	t.Helper()
	stacked := fixture(t, name)
	reasons, err := SchemaRefusals(stacked)
	if err != nil {
		t.Fatal(err)
	}
	volumes, exports := fixtureRoots(t, stacked)
	held, err := BaselineRefusals(fixtureBaseline(t, name), stacked, volumes, exports, "/CHECKOUT")
	if err != nil {
		t.Fatal(err)
	}
	return append(reasons, held...)
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "stacks", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// fixtureBaseline is the release alone under the roots the fixture was rendered with.
func fixtureBaseline(t *testing.T, name string) []byte {
	t.Helper()
	if raw, err := os.ReadFile(filepath.Join("testdata", "stacks", "baseline-"+name+".json")); err == nil {
		return raw
	}
	return fixture(t, "baseline")
}

// fixtureRoots are the volumes path and the exports folder a fixture was rendered with: its x-flmnt-roots under /HOME,
// else ~/.flmnt/volumes and ~/.flmnt/exports there.
func fixtureRoots(t *testing.T, stacked []byte) (string, string) {
	t.Helper()
	var doc struct {
		Roots struct {
			Volumes string `json:"volumes"`
			Exports string `json:"exports"`
		} `json:"x-flmnt-roots"`
	}
	if err := json.Unmarshal(stacked, &doc); err != nil {
		t.Fatal(err)
	}
	root := func(value, fallback string) string {
		if value == "" {
			value = fallback
		}
		return "/HOME/" + value
	}
	return root(doc.Roots.Volumes, ".flmnt/volumes"), root(doc.Roots.Exports, ".flmnt/exports")
}
