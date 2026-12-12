//go:build harness

package harness

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/99designs/keyring"
)

// TestFlmntsBaselineStoresComeUpHealthyOnTheSecretsTheCLIMints runs mmmnt/flmnt's own compose.yaml (the checkout
// FLMNT_CHECKOUT names) on real Docker with the values EnsureNodeSecrets mints into an in-memory keyring and hands as
// the compose process's environment, and requires each store healthy: the CLI's passwords, CA and RSA keys are ones the
// stores accept. Opt-in: go test -tags harness ./internal/harness with FLMNT_CHECKOUT set; it never touches the real
// keychain, and its compose project is its own and is taken down.
func TestFlmntsBaselineStoresComeUpHealthyOnTheSecretsTheCLIMints(t *testing.T) {
	checkout := os.Getenv("FLMNT_CHECKOUT")
	if checkout == "" {
		t.Skip("FLMNT_CHECKOUT names no flmnt checkout")
	}
	secrets, err := EnsureNodeSecrets(keyring.NewArrayKeyring(nil))
	if err != nil {
		t.Fatal(err)
	}
	volumes := t.TempDir()
	if err := WriteCertificates(volumes, secrets); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"eventstore/data", "eventstore/logs", "neo4j/data", "neo4j/logs", "redis"} {
		if err := os.MkdirAll(filepath.Join(volumes, dir), 0o777); err != nil {
			t.Fatal(err)
		}
		_ = os.Chmod(filepath.Join(volumes, dir), 0o777) // the event store runs as its own non-root user
	}
	project := "flmnt-cli-stores-" + strings.ToLower(filepath.Base(volumes))
	compose := func(args ...string) ([]byte, error) {
		c := exec.Command("docker", append([]string{"compose", "-p", project, "-f", filepath.Join(checkout, "compose.yaml")}, args...)...)
		c.Env = append(os.Environ(), append([]string{"FLMNT_VOLUMES_PATH=" + volumes}, secrets.Env()...)...)
		return c.CombinedOutput()
	}
	t.Cleanup(func() { _, _ = compose("down", "-v", "-t", "5") })
	if out, err := compose("up", "-d", "--wait", "--wait-timeout", "240"); err != nil {
		t.Fatalf("the baseline did not come up healthy on the CLI's secrets: %v\n%s", err, out)
	}
	if matches, _ := filepath.Glob(filepath.Join(volumes, "certs", "*", "*.key")); len(matches) > 0 {
		t.Fatalf("a key was written under the volumes path: %v", matches)
	}
}
