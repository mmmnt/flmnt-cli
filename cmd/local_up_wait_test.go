package cmd

import (
	"strings"
	"testing"
)

/*
D4 (the v2.4.0 release candidate): local up returns only once every service is healthy (a service with no health check:
running; a one-shot job: finished), so a client connecting the moment it returns finds the MCP serving. The wait is
bounded at 200 seconds, the bound flmnt's own integration tier gives the same stack (xtask/src/integration.rs), so a
stalled pull or a dependency that never starts cannot hang it (L21's run).
*/
func TestLocalUpWaitsForEveryServicesHealthBoundedAt200Seconds(t *testing.T) {
	out, _, err := runLocalHarness(t, `{"compose_files":["compose.yaml"]}`, "up")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out, " up -d --wait --wait-timeout 200\n") {
		t.Fatalf("docker was run as %q", out)
	}
}

// withDockerStub runs the harness tests in it with script as docker.
func withDockerStub(t *testing.T, script string) {
	t.Helper()
	orig := dockerStub
	dockerStub = script
	t.Cleanup(func() { dockerStub = orig })
}

// D4: when the wait ends with services not healthy, the refusal names each, with the state compose reports for it:
// unhealthy, still starting, or exited with a failure. A healthy one, a running one with no health check and a
// one-shot job that finished are not named.
func TestLocalUpThatTimesOutNamesTheServicesThatWereNotHealthy(t *testing.T) {
	withDockerStub(t, `#!/bin/sh
[ "$1" = version ] && { echo 29.0.0; exit 0; }
case "$*" in
*" up "*) echo "container flmnt-mcp is unhealthy" >&2; exit 1;;
*" ps "*)
  echo '{"Service":"flmnt-core","State":"running","Health":"healthy","ExitCode":0}'
  echo '{"Service":"flmnt-mcp","State":"running","Health":"starting","ExitCode":0}'
  echo '{"Service":"flmnt-engine","State":"running","Health":"unhealthy","ExitCode":0}'
  echo '{"Service":"flmnt-router","State":"running","Health":"","ExitCode":0}'
  echo '{"Service":"flmnt-workflow-schema","State":"exited","Health":"","ExitCode":0}'
  echo '{"Service":"flmnt-seed","State":"exited","Health":"","ExitCode":3}'
  exit 0;;
esac
`)
	_, _, err := runLocalHarness(t, `{"compose_files":["compose.yaml"]}`, "up")
	if err == nil {
		t.Fatal("local up reported success")
	}
	msg := err.Error()
	for _, want := range []string{"200 seconds", "flmnt-mcp (starting)", "flmnt-engine (unhealthy)", "flmnt-seed (exited 3)"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("the refusal does not name %q: %s", want, msg)
		}
	}
	for _, not := range []string{"flmnt-core", "flmnt-router", "flmnt-workflow-schema"} {
		if strings.Contains(msg, not) {
			t.Fatalf("the refusal names %s, which was healthy: %s", not, msg)
		}
	}
}

// D4: compose's older ps prints one JSON array; it is read the same way.
func TestLocalUpThatTimesOutReadsComposesArrayForm(t *testing.T) {
	withDockerStub(t, `#!/bin/sh
[ "$1" = version ] && { echo 29.0.0; exit 0; }
case "$*" in
*" up "*) exit 1;;
*" ps "*) echo '[{"Service":"flmnt-mcp","State":"running","Health":"starting","ExitCode":0}]'; exit 0;;
esac
`)
	_, _, err := runLocalHarness(t, `{"compose_files":["compose.yaml"]}`, "up")
	if err == nil || !strings.Contains(err.Error(), "flmnt-mcp (starting)") {
		t.Fatalf("%v", err)
	}
}
