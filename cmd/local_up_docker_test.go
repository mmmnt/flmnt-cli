package cmd

import (
	"strings"
	"testing"
)

// localUpOnDocker runs `flmnt local up` on a signed baseline, with a daemon reporting version ("" for a daemon that
// does not answer) and Compose rendering a stack the schema and the baseline accept.
func localUpOnDocker(t *testing.T, version string) (string, error) {
	t.Helper()
	release := newSigner(t)
	trust(t, release)
	withBaseline(t, func(t *testing.T, home string) { cacheBaseline(t, home, release) })
	composeRenders(t, "accepted-edge-service")
	dockerStub = strings.Replace(dockerStub, "version*) echo 29.0.0 ;;",
		`version*) [ -n "$FAKE_DOCKER_VERSION" ] || { echo "Cannot connect to the Docker daemon" >&2; exit 1; }; echo "$FAKE_DOCKER_VERSION" ;;`, 1)
	t.Setenv("FAKE_DOCKER_VERSION", version)
	out, _, err := runLocalHarness(t, `{"compose_files":["compose.yaml"],"volumes_path":"`+t.TempDir()+`"}`, "up")
	return out, err
}

// The workflow engine's health check mounts the admin-tools image into the engine, which only Docker Engine 28 or later
// can do (FLMNT-ADR-013 amendment of 2026-12-13, as built): an older daemon is refused before anything runs, by name.
func TestLocalUpRefusesADockerEngineOlderThan28AndRunsNothing(t *testing.T) {
	out, err := localUpOnDocker(t, "27.5.1")
	if err == nil || strings.Contains(out, " up -d") {
		t.Fatalf("local up ran on Docker Engine 27: %q (%v)", out, err)
	}
	for _, want := range []string{"Docker Engine 28", "27.5.1"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("the refusal does not name %q: %v", want, err)
		}
	}
}

func TestLocalUpRunsOnDockerEngine28OrLater(t *testing.T) {
	for _, version := range []string{"28.0.0", "29.10.1"} {
		t.Run(version, func(t *testing.T) {
			out, err := localUpOnDocker(t, version)
			if err != nil || !strings.Contains(out, " up -d") {
				t.Fatalf("local up did not run on Docker Engine %s: %q (%v)", version, out, err)
			}
		})
	}
}

func TestLocalUpRefusesWhenTheDockerDaemonDoesNotAnswerAndRunsNothing(t *testing.T) {
	out, err := localUpOnDocker(t, "")
	if err == nil || strings.Contains(out, " up -d") {
		t.Fatalf("local up ran with no daemon answering: %q (%v)", out, err)
	}
	if !strings.Contains(err.Error(), "Cannot connect to the Docker daemon") {
		t.Fatalf("the refusal does not carry docker's reason: %v", err)
	}
}
