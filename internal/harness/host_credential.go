package harness

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
)

// HostCredentialSecret is the node's secret core compares a presented host credential against (FLMNT-SCAF-28;
// compose.yaml's flmnt-host-credential): the credential's lower-case hex SHA-256, under the volumes path. The
// credential itself stays in the keychain (HA-1, flmnt decision fecb5495).
func HostCredentialSecret(volumes string) string {
	return filepath.Join(volumes, "secrets", "flmnt-host-credential")
}

// WriteHostCredentialHash writes the credential's SHA-256 to the node's secret, 0600 in a 0700 folder.
func WriteHostCredentialHash(volumes, credential string) error {
	path := HostCredentialSecret(volumes)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	sum := sha256.Sum256([]byte(credential))
	if err := os.WriteFile(path, []byte(hex.EncodeToString(sum[:])), 0o600); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}
