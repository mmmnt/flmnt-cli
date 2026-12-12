package harness

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// LocalIdentitySecret is the node's local identity, which core and engine read for its sub alone (FLMNT-SCAF-24,
// CP-7; compose.yaml's flmnt-local-identity).
func LocalIdentitySecret(volumes string) string {
	return filepath.Join(volumes, "secrets", "flmnt-local-identity")
}

// WriteLocalIdentity writes the identity's sub and creation time to the node's secret, 0600 in a 0700 folder; the
// salt and history stay in the keychain.
func WriteLocalIdentity(volumes, sub, createdAt string) error {
	raw, err := json.Marshal(struct {
		Sub       string `json:"sub"`
		CreatedAt string `json:"created_at"`
	}{sub, createdAt})
	if err != nil {
		return err
	}
	path := LocalIdentitySecret(volumes)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}
