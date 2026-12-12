package harness

import (
	"crypto/sha256"
	"encoding/hex"
)

// HostCredentialHash is the node's secret core compares a presented host credential against (FLMNT-SCAF-28;
// compose.yaml's flmnt-host-credential): the credential's lower-case hex SHA-256. The credential stays in the
// keychain (HA-1, flmnt decision fecb5495), and the hash reaches compose from the CLI's environment (SL-1).
func HostCredentialHash(credential string) string {
	sum := sha256.Sum256([]byte(credential))
	return hex.EncodeToString(sum[:])
}
