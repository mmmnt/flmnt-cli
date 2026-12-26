package harness

import (
	"errors"
	"strings"
	"testing"
)

// fakeDocker answers `docker ps -q` with ids and `docker inspect` with each id's mounts; nothing reaches Docker.
func fakeDocker(t *testing.T, ids string, mounts map[string]string) *[][]string {
	t.Helper()
	var calls [][]string
	saved := DockerOutput
	DockerOutput = func(args ...string) ([]byte, error) {
		calls = append(calls, args)
		switch args[0] {
		case "ps":
			return []byte(ids), nil
		case "inspect":
			return []byte(mounts[args[len(args)-1]]), nil
		}
		return nil, errors.New("unexpected docker call")
	}
	t.Cleanup(func() { DockerOutput = saved })
	return &calls
}

// XP-2 (a): the folder is the one the running core binds at /var/lib/flmnt/exports, read from Docker.
func TestNodeExportsFolderIsTheRunningCoresBind(t *testing.T) {
	calls := fakeDocker(t, "c0ffee\n", map[string]string{
		"c0ffee": `[{"Type":"volume","Source":"/var/lib/docker/volumes/s/_data","Destination":"/run/secrets"},` +
			`{"Type":"bind","Source":"/home/person/.flmnt/exports","Destination":"/var/lib/flmnt/exports"}]`,
	})
	got, err := NodeExportsFolder()
	if err != nil || got != "/home/person/.flmnt/exports" {
		t.Fatalf("got %q (%v)", got, err)
	}
	if strings.Join((*calls)[0], " ") != "ps -q --filter label=com.docker.compose.service=flmnt-core" {
		t.Fatalf("asked %v", (*calls)[0])
	}
}

// No core running, or a core with no exports bind (a release older than the folder), is ErrNoExportsBind.
func TestNodeExportsFolderWithNoBindIsErrNoExportsBind(t *testing.T) {
	fakeDocker(t, "", nil)
	if _, err := NodeExportsFolder(); !errors.Is(err, ErrNoExportsBind) {
		t.Fatalf("no core: %v", err)
	}
	fakeDocker(t, "c0ffee\n", map[string]string{"c0ffee": `[{"Type":"volume","Source":"x","Destination":"/run/secrets"}]`})
	if _, err := NodeExportsFolder(); !errors.Is(err, ErrNoExportsBind) {
		t.Fatalf("no bind: %v", err)
	}
}

func TestNodeExportsFolderRefusesTwoCoresBindingDifferentFolders(t *testing.T) {
	fakeDocker(t, "a\nb\n", map[string]string{
		"a": `[{"Type":"bind","Source":"/one","Destination":"/var/lib/flmnt/exports"}]`,
		"b": `[{"Type":"bind","Source":"/two","Destination":"/var/lib/flmnt/exports"}]`,
	})
	if _, err := NodeExportsFolder(); err == nil || !strings.Contains(err.Error(), "/one, /two") {
		t.Fatalf("got %v", err)
	}
}
