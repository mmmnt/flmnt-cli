package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mmmnt/flmnt-cli/v2/internal/harness"
)

// stackStub answers `docker compose ... config --format json` with a rendering from internal/harness/testdata/stacks,
// made by Compose itself from mmmnt/flmnt's compose.yaml and tests/stacks (FLMNT-SEC-16's fixtures): the baseline's
// alone when one file is given, the stacked one otherwise; its /VOLUMES and /CHECKOUT become the run's own paths.
const stackStub = `#!/bin/sh
case "$*" in
*" config --format json"*)
  n=$(printf '%s\n' "$@" | grep -c '^-f$')
  if [ "$n" -gt 1 ]; then f="$FAKE_STACK_JSON"; else f="$FAKE_BASE_JSON"; fi
  sed -e "s|/CHECKOUT|$(pwd)|g" -e "s|/VOLUMES|$FLMNT_VOLUMES_PATH|g" "$f" ;;
version*) echo 29.0.0 ;;
*) echo "$FLMNT_VOLUMES|$*" ;;
esac
`

// judgedStack runs `flmnt local up` on a signed baseline with the checkout's compose.yaml stacked on it, Compose
// rendering the named fixture, and the schema as flmnt's own test holds it while the baseline lacks its services.
func judgedStack(t *testing.T, fixture string) (string, error) {
	t.Helper()
	release := newSigner(t)
	trust(t, release)
	withBaseline(t, func(t *testing.T, home string) { cacheBaseline(t, home, release) })
	composeRenders(t, fixture)
	out, _, err := runLocalHarness(t, `{"compose_files":["compose.yaml"],"volumes_path":"`+t.TempDir()+`"}`, "up")
	return out, err
}

// composeRenders makes the stub docker render the named fixture as the stacked result, and the baseline's rendering alone.
func composeRenders(t *testing.T, fixture string) {
	t.Helper()
	stub := dockerStub
	dockerStub = stackStub
	t.Cleanup(func() { dockerStub = stub })
	stacks, _ := filepath.Abs(filepath.Join("..", "internal", "harness", "testdata", "stacks"))
	t.Setenv("FAKE_BASE_JSON", filepath.Join(stacks, "baseline.json"))
	t.Setenv("FAKE_STACK_JSON", filepath.Join(stacks, fixture+".json"))
	schemaWithoutTheServicesTheBaselineLacks(t)
}

func schemaWithoutTheServicesTheBaselineLacks(t *testing.T) {
	t.Helper()
	var schema map[string]any
	if err := json.Unmarshal([]byte(harness.Schema), &schema); err != nil {
		t.Fatal(err)
	}
	services := schema["properties"].(map[string]any)["services"].(map[string]any)
	var kept []any
	for _, name := range services["required"].([]any) {
		if !strings.HasPrefix(name.(string), "flmnt-") || name == "flmnt-eventstore" || name == "flmnt-neo4j" || name == "flmnt-redis" ||
			strings.HasPrefix(name.(string), "flmnt-workflow") {
			kept = append(kept, name)
		}
	}
	services["required"] = kept
	raw, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	orig := harness.Schema
	harness.Schema = string(raw)
	t.Cleanup(func() { harness.Schema = orig })
}

func TestLocalUpRefusesAStackedResultTheHarnessSchemaRefusesAndRunsNothing(t *testing.T) {
	out, err := judgedStack(t, "refused-privileged")
	if err == nil || strings.Contains(out, " up -d") {
		t.Fatalf("local up ran a stack that runs a service privileged: %q (%v)", out, err)
	}
	if !strings.Contains(err.Error(), "harness.schema.json") {
		t.Fatalf("the refusal does not say the schema refused it: %v", err)
	}
}

func TestLocalUpRunsAStackedResultTheSchemaAndTheBaselineAccept(t *testing.T) {
	out, err := judgedStack(t, "accepted-edge-service")
	if err != nil || !strings.Contains(out, " up -d") {
		t.Fatalf("local up did not run a stack that adds a service on flmnt-edge alone: %q (%v)", out, err)
	}
}

func TestLocalUpRefusesAStackThatChangesABaselineServicesImageAndRunsNothing(t *testing.T) {
	out, err := judgedStack(t, "refused-baseline-image-changed")
	if err == nil || strings.Contains(out, " up -d") {
		t.Fatalf("local up ran a stack that swaps a baseline store's image: %q (%v)", out, err)
	}
	if !strings.Contains(err.Error(), "its image differs from the baseline's") {
		t.Fatalf("the refusal does not name the changed image: %v", err)
	}
}

func TestLocalUpRefusesAStackThatMountsAHostPathOutsideTheVolumesPathAndTheCheckoutAndRunsNothing(t *testing.T) {
	out, err := judgedStack(t, "refused-host-path")
	if err == nil || strings.Contains(out, " up -d") {
		t.Fatalf("local up ran a stack that mounts /etc: %q (%v)", out, err)
	}
	if !strings.Contains(err.Error(), "mounts the host path /etc, outside the volumes path and the checkout") {
		t.Fatalf("the refusal does not name the host path: %v", err)
	}
}

// X4 (XP-4): an exports folder inside the volumes path is refused before anything runs, naming both and the two ways
// out (FLMNT-ADR-013 amendment of 2026-12-17).
func TestLocalUpRefusesAnExportsFolderInsideTheVolumesPathAndRunsNothing(t *testing.T) {
	release := newSigner(t)
	trust(t, release)
	withBaseline(t, func(t *testing.T, home string) { cacheBaseline(t, home, release) })
	composeRenders(t, "accepted-edge-service")
	volumes := t.TempDir()
	out, _, err := runLocalHarness(t, `{"compose_files":["compose.yaml"],"volumes_path":"`+volumes+`","exports_path":"`+volumes+`/exports"}`, "up")
	if err == nil || strings.Contains(out, " up -d") {
		t.Fatalf("local up ran with the exports folder inside the volumes path: %q (%v)", out, err)
	}
	if !strings.Contains(err.Error(), "the exports folder "+volumes+"/exports and the volumes path "+volumes+" overlap") {
		t.Fatalf("the refusal does not name the overlap: %v", err)
	}
	if _, err := os.Stat(volumes + "/exports"); !os.IsNotExist(err) {
		t.Fatalf("a refused stack left the exports folder behind: %v", err)
	}
}
