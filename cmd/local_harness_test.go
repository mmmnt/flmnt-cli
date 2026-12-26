package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/99designs/keyring"
	"github.com/mmmnt/flmnt-cli/v2/internal/harness"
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
	if err != nil || !strings.HasPrefix(out, filepath.Join(home, ".flmnt", "volumes")+"|compose -f <project>/compose.yml ps\n") {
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

// X1, X2 (FLMNT-ADR-013 amendment of 2026-12-17): local up makes the default exports folder, ~/.flmnt/exports, at 0700
// with its .gitignore, and hands its path to compose as FLMNT_EXPORTS_PATH.
func TestLocalUpMakesTheExportsFolderAndHandsItToCompose(t *testing.T) {
	stub := dockerStub
	dockerStub = "#!/bin/sh\necho \"$FLMNT_EXPORTS_PATH\"\n"
	t.Cleanup(func() { dockerStub = stub })
	t.Setenv("FLMNT_EXPORTS_PATH", "")
	out, home, err := runLocalHarness(t, `{"compose_files":["compose.yaml"]}`, "up")
	exports := filepath.Join(home, ".flmnt", "exports")
	if err != nil || out != exports+"\n" {
		t.Fatalf("docker got %q (%v), want %q", out, err, exports)
	}
	info, err := os.Stat(exports)
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("exports folder: %v (%v), want 0700", info, err)
	}
	if body, err := os.ReadFile(filepath.Join(exports, ".gitignore")); err != nil || string(body) != "*\n!.gitignore\n" {
		t.Fatalf(".gitignore = %q (%v)", body, err)
	}
}

// Every compose call carries the folder, since the release's bind refuses to render without it; only up makes it.
func TestLocalDownHandsTheDeclaredExportsFolderAndMakesNothing(t *testing.T) {
	stub := dockerStub
	dockerStub = "#!/bin/sh\necho \"$FLMNT_EXPORTS_PATH\"\n"
	t.Cleanup(func() { dockerStub = stub })
	exports := filepath.Join(t.TempDir(), "archives")
	out, _, err := runLocalHarness(t, `{"compose_files":["compose.yaml"],"exports_path":"`+exports+`"}`, "down")
	if err != nil || out != exports+"\n" {
		t.Fatalf("docker got %q (%v)", out, err)
	}
	if _, err := os.Stat(exports); !os.IsNotExist(err) {
		t.Fatalf("local down made the exports folder: %v", err)
	}
}

// A relative exports_path is read against the directory holding .flmnt.json (X1).
func TestLocalUpReadsARelativeExportsPathAgainstTheCheckout(t *testing.T) {
	stub := dockerStub
	dockerStub = "#!/bin/sh\necho \"$FLMNT_EXPORTS_PATH\"\n"
	t.Cleanup(func() { dockerStub = stub })
	out, _, err := runLocalHarness(t, `{"compose_files":["compose.yaml"],"exports_path":"archives"}`, "up")
	if err != nil || out != "<project>/archives\n" {
		t.Fatalf("docker got %q (%v)", out, err)
	}
}

// stubNodeExports makes the running core bind folder at its exports directory, or bind none when folder is "".
func stubNodeExports(t *testing.T, folder string) {
	t.Helper()
	saved := harness.DockerOutput
	harness.DockerOutput = func(args ...string) ([]byte, error) {
		switch {
		case args[0] == "ps" && folder != "":
			return []byte("c0ffee\n"), nil
		case args[0] == "ps":
			return nil, nil
		default:
			return []byte(`[{"Type":"bind","Source":"` + folder + `","Destination":"/var/lib/flmnt/exports"}]`), nil
		}
	}
	t.Cleanup(func() { harness.DockerOutput = saved })
}

// X5, XP-2 (a): local status prints the folder the running core binds.
func TestLocalStatusPrintsTheExportsFolderTheRunningCoreBinds(t *testing.T) {
	exports := t.TempDir()
	stubNodeExports(t, exports)
	out, _, err := runLocalHarness(t, `{"compose_files":["compose.yml"],"exports_path":"`+exports+`"}`, "status")
	if err != nil || !strings.HasSuffix(out, "ps\nExports folder: "+exports+"\n") {
		t.Fatalf("local status: %q (%v)", out, err)
	}
}

// XP-2 (a): when this checkout declares another folder, local status says which one the node uses.
func TestLocalStatusSaysWhenTheCheckoutDeclaresAnotherExportsFolder(t *testing.T) {
	node, declared := t.TempDir(), t.TempDir()
	stubNodeExports(t, node)
	out, _, err := runLocalHarness(t, `{"compose_files":["compose.yml"],"exports_path":"`+declared+`"}`, "status")
	want := "Exports folder: " + node + "\nThe node writes archives to " + node + "; this checkout declares " + declared + ", which takes effect at the next `flmnt local up`.\n"
	if err != nil || !strings.HasSuffix(out, want) {
		t.Fatalf("local status: %q (%v)", out, err)
	}
}

// With no core binding a folder, local status names the declared one and when it takes effect.
func TestLocalStatusNamesTheDeclaredExportsFolderWhenNoCoreBindsOne(t *testing.T) {
	stubNodeExports(t, "")
	out, home, err := runLocalHarness(t, `{"compose_files":["compose.yml"]}`, "status")
	want := "Exports folder: " + filepath.Join(home, ".flmnt", "exports") + " (declared; no running core binds it: it takes effect at the next `flmnt local up`)\n"
	if err != nil || !strings.HasSuffix(out, want) {
		t.Fatalf("local status: %q (%v)", out, err)
	}
}
