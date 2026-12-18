package cmd

import (
	"strings"
	"testing"
)

// D4 (the v2.4.0 release candidate): local up returns only once every service is healthy (a service with no health
// check: running; a one-shot job: finished), so a client connecting the moment it returns finds the MCP serving. It
// sets no wait timeout of its own: each service's declared health check bounds the wait.
func TestLocalUpWaitsForEveryServicesHealthWithNoTimeoutOfItsOwn(t *testing.T) {
	out, _, err := runLocalHarness(t, `{"compose_files":["compose.yaml"]}`, "up")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out, " up -d --wait\n") || strings.Contains(out, "--wait-timeout") || strings.Contains(out, "--timeout") {
		t.Fatalf("docker was run as %q", out)
	}
}
