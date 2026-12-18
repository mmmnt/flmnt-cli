package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/99designs/keyring"
	"github.com/mmmnt/flmnt-cli/v2/internal/identity"
)

// runLocalHarness runs `flmnt local <args>` in a checkout holding cfg, with a stub docker on PATH
// that prints the volumes path it was given and its arguments.
// dockerStub is the stub docker runLocalHarness puts on PATH; its daemon is Docker Engine 29.
var dockerStub = "#!/bin/sh\n[ \"$1\" = version ] && { echo 29.0.0; exit 0; }\necho \"$FLMNT_VOLUMES|$*\"\n"

// beforeLocalHarness, when set, prepares the HOME runLocalHarness gives the CLI before it runs.
var beforeLocalHarness func(t *testing.T, home string)

// ringStubbed is set while a test holds an in-memory identity keyring (stubIdentityRing); runLocalHarness gives any
// other test one of its own, so `flmnt local` never reaches the real keychain from a test.
var ringStubbed bool

// noLocalLogin, when set, runs runLocalHarness on a machine that has not run `flmnt login --local`; otherwise the
// machine holds a local identity and a host credential, as every real `local up` of the baseline needs (D5).
var noLocalLogin bool

func runLocalHarness(t *testing.T, cfg string, args ...string) (string, string, error) {
	t.Helper()
	home, project, bin := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	if !ringStubbed {
		ring := keyring.NewArrayKeyring(nil)
		orig := identity.OpenRing
		identity.OpenRing = func() (keyring.Keyring, error) { return ring, nil }
		t.Cleanup(func() { identity.OpenRing = orig })
	}
	if beforeLocalHarness != nil {
		beforeLocalHarness(t, home)
	}
	if !noLocalLogin {
		if _, err := identity.Load(); err != nil {
			if err := identity.Save(identity.Derive("marker", "person")); err != nil {
				t.Fatal(err)
			}
		}
		if _, _, err := identity.EnsureHostCredential(); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(dockerStub), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if cfg != "" {
		if err := os.WriteFile(filepath.Join(project, ".flmnt.json"), []byte(cfg), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	wd, _ := os.Getwd()
	if err := os.Chdir(project); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })
	var out, errb bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&errb)
	rootCmd.SetArgs(append([]string{"local"}, args...))
	err := rootCmd.Execute()
	real, _ := filepath.EvalSymlinks(project)
	return strings.ReplaceAll(strings.ReplaceAll(out.String(), real, "<project>"), project, "<project>"), home, err
}

func TestLocalUpStartsTheStackWithTheVolumesPath(t *testing.T) {
	out, home, err := runLocalHarness(t, `{"compose_files":["docker/local.yml"],"env_file":".env.local"}`, "up")
	if err != nil {
		t.Fatalf("local up: %v", err)
	}

	want := filepath.Join(home, ".flmnt", "volumes") + "|compose -f <project>/docker/local.yml --env-file <project>/.env.local up -d --wait --wait-timeout 200\n"
	if out != want {
		t.Fatalf("docker got\n %q\nwant\n %q", out, want)
	}
}

func TestLocalDownStopsTheStackAndLeavesTheVolumes(t *testing.T) {
	out, home, err := runLocalHarness(t, `{"compose_files":["compose.yml"]}`, "down")
	if err != nil || out != filepath.Join(home, ".flmnt", "volumes")+"|compose -f <project>/compose.yml down --remove-orphans\n" {
		t.Fatalf("local down: %q (%v)", out, err)
	}
}

func TestLocalStatusListsTheStacksServices(t *testing.T) {
	out, home, err := runLocalHarness(t, `{"compose_files":["compose.yml"]}`, "status")
	if err != nil || out != filepath.Join(home, ".flmnt", "volumes")+"|compose -f <project>/compose.yml ps\n" {
		t.Fatalf("local status: %q (%v)", out, err)
	}
}

func TestLocalComposePassesAnyComposeCallThroughOnTheSameStack(t *testing.T) {
	volumes := t.TempDir()
	out, _, err := runLocalHarness(t, `{"compose_files":["compose.yml"],"volumes_path":"`+volumes+`"}`, "compose", "--profile", "tools", "run", "--rm", "seed")
	if err != nil || out != volumes+"|compose -f <project>/compose.yml --profile tools run --rm seed\n" {
		t.Fatalf("local compose: %q (%v)", out, err)
	}
}

func TestLocalUpRefusesWhenThereIsNoHarnessToRun(t *testing.T) {
	out, _, err := runLocalHarness(t, `{}`, "up")
	if err == nil || out != "" || !strings.Contains(err.Error(), "compose_files") {
		t.Fatalf("local up with no harness: %q (%v)", out, err)
	}
}

// flmnt's own compose.yaml names the volumes path FLMNT_VOLUMES_PATH (its secrets refuse to render without it); a
// checkout's compose files read FLMNT_VOLUMES. Both are given the same path.
func TestLocalUpGivesTheVolumesPathUnderBothNamesTheComposeFilesRead(t *testing.T) {
	stub := dockerStub
	dockerStub = "#!/bin/sh\necho \"$FLMNT_VOLUMES|$FLMNT_VOLUMES_PATH\"\n"
	t.Cleanup(func() { dockerStub = stub })
	t.Setenv("FLMNT_VOLUMES_PATH", "")
	volumes := t.TempDir()
	out, _, err := runLocalHarness(t, `{"compose_files":["compose.yaml"],"volumes_path":"`+volumes+`"}`, "up")
	if err != nil || out != volumes+"|"+volumes+"\n" {
		t.Fatalf("docker got %q (%v)", out, err)
	}
}
