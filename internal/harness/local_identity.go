package harness

import "encoding/json"

// LocalIdentityJSON is the node's local identity secret, in the CLI's local-identity.json shape, of which core reads
// `sub` (CP-7 370cb8d5, CP-16 f188ab88); the salt and the history stay in the keychain. It reaches compose from the
// CLI's environment (SL-1).
func LocalIdentityJSON(sub, createdAt string) (string, error) {
	raw, err := json.Marshal(map[string]string{"sub": sub, "created_at": createdAt})
	return string(raw), err
}
