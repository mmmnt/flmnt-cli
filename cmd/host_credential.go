package cmd

import "github.com/mmmnt/flmnt-cli/v2/internal/identity"

// hostCredentialFor is the held host credential (minted when none is held), or a new one with rotate.
func hostCredentialFor(rotate bool) (string, error) {
	if rotate {
		return identity.RotateHostCredential()
	}
	cred, _, err := identity.EnsureHostCredential()
	return cred, err
}
