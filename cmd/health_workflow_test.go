package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// stubDockerPS puts a docker on PATH that answers `docker ps` with status (no line when empty) and fails when status is
// "FAIL", recording the arguments it was called with.
func stubDockerPS(t *testing.T, status string) string {
	t.Helper()
	bin := t.TempDir()
	args := filepath.Join(bin, "args")
	script := "#!/bin/sh\necho \"$*\" > " + args + "\n"
	switch status {
	case "FAIL":
		script += "echo 'Cannot connect to the Docker daemon' >&2\nexit 1\n"
	case "":
	default:
		script += "printf '%s\\n' '" + status + "'\n"
	}
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return args
}

// flmnt health reads the workflow engine's own health check, the one compose runs, like the node's other services
// (FLMNT-ADR-013 amendment of 2026-12-13, Consequences): healthy is ok, anything else is down with what docker says.
func TestHealthReadsTheWorkflowEnginesHealthCheck(t *testing.T) {
	for status, wantOK := range map[string]bool{
		"Up 3 minutes (healthy)":          true,
		"Up 9 seconds (health: starting)": false,
		"Up 2 hours (unhealthy)":          false,
		"Exited (1) 4 minutes ago":        false,
	} {
		args := stubDockerPS(t, status)
		r, ok := workflowResult()
		if !ok {
			t.Fatalf("%q: health did not report the engine", status)
		}
		if r.Service != "workflow" || r.OK != wantOK {
			t.Fatalf("%q: got %+v, want ok=%v", status, r, wantOK)
		}
		if !wantOK && !strings.Contains(r.Message, status) {
			t.Fatalf("%q: the result does not carry docker's status: %+v", status, r)
		}
		called, _ := os.ReadFile(args)
		if !strings.Contains(string(called), "label=com.docker.compose.service=flmnt-workflow") {
			t.Fatalf("docker was not asked for the engine's container: %s", called)
		}
	}
}

// With no node on this machine, or no docker answering, there is no engine to report: health stays about the server.
func TestHealthLeavesTheWorkflowEngineOutWhenNoNodeRuns(t *testing.T) {
	for _, status := range []string{"", "FAIL"} {
		stubDockerPS(t, status)
		if r, ok := workflowResult(); ok {
			t.Fatalf("docker answering %q: health reported %+v", status, r)
		}
	}
}
