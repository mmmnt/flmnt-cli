package cmd

import (
	"errors"
	"os"

	"github.com/mmmnt/flmnt-cli/v2/internal/harness"
	"github.com/mmmnt/flmnt-cli/v2/internal/identity"
	"github.com/mmmnt/flmnt-cli/v2/internal/setup"
)

// checkoutVolumesPath is the volumes path `flmnt local up` runs with from here: the checkout's volumes_path, else
// ~/.flmnt/volumes.
func checkoutVolumesPath() (string, error) {
	pc, err := setup.LoadProjectConfig("")
	if errors.Is(err, os.ErrNotExist) || pc == nil {
		pc = &setup.ProjectConfig{}
	} else if err != nil {
		return "", err
	}
	return harness.VolumesPath(pc)
}

// placeHostCredentialHash writes the credential's SHA-256 into the node's secrets under the checkout's volumes path.
func placeHostCredentialHash(credential string) error {
	volumes, err := checkoutVolumesPath()
	if err != nil {
		return err
	}
	return harness.WriteHostCredentialHash(volumes, credential)
}

// hostCredentialFor is the held host credential (minted when none is held), or a new one with rotate.
func hostCredentialFor(rotate bool) (string, error) {
	if rotate {
		return identity.RotateHostCredential()
	}
	cred, _, err := identity.EnsureHostCredential()
	return cred, err
}
