package auth

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/99designs/keyring"
)

// identityService is the keychain service the machine's LOCAL IDENTITY lives under (QRM-ADR-016
// §5f–§5g). It is deliberately not the tokens' service: DeleteAllTokens enumerates and removes every
// item under keychainService and removes ~/.flmnt/keyring whole, and the identity must survive
// every logout and every login of the other kind.
const identityService = "flmnt-identity"

// ErrNoSecretService: no OS keychain answered, and the identity ring is kept in nothing else (rank 215, option (b)).
var ErrNoSecretService = errors.New("no OS keychain answered")

// identityKeychainConfig is the identity ring's configuration. It holds the identity, the host credential and the
// local node's secrets, so its backends are the OS keychains alone, never the file backend: that file's encryption
// password is a constant in flmnt's source, which leaves the file mode as its only protection (rank 215, option (b),
// the founder 2026-12-17). FileDir and the password name the file an older build wrote, and are read only to find it.
func identityKeychainConfig() keyring.Config {
	fileDir := ""
	if dir, err := ConfigDir(); err == nil {
		fileDir = filepath.Join(dir, "identity")
	}
	var backends []keyring.BackendType
	for _, b := range keychainConfig().AllowedBackends {
		if b != keyring.FileBackend {
			backends = append(backends, b)
		}
	}
	return keyring.Config{
		ServiceName:      identityService,
		AllowedBackends:  backends,
		FileDir:          fileDir,
		FilePasswordFunc: func(string) (string, error) { return identityService, nil },
	}
}

// openIdentityBackend opens the platform keyring; a var so tests never reach a real one.
var openIdentityBackend = keyring.Open

// OpenIdentityRing is the identity's keyring: the macOS Keychain through the `security` CLI where
// that is the token path too, else the OS keychain keyring.Open selects, never the tokens' items. With
// none answering (Linux with no Secret Service), it is refused with how to start one.
var OpenIdentityRing = func() (keyring.Keyring, error) {
	if usingSecurityKeychain() {
		return newSecurityKeyringFor(identityService), nil
	}
	ring, err := openIdentityBackend(identityKeychainConfig())
	if err != nil {
		return nil, fmt.Errorf("%w (%v): the identity, the host credential and the local node's secrets are kept only in an OS keychain. "+
			"On Linux, start a Secret Service and run the command again: log in to a desktop session (GNOME or KDE starts one), or, "+
			"headless, run `eval \"$(dbus-launch --sh-syntax)\"` and then `gnome-keyring-daemon --unlock --components=secrets` "+
			"(it reads the keyring's password on stdin), or enable KeePassXC's Secret Service integration", ErrNoSecretService, err)
	}
	return ring, nil
}

// IdentityStorageDescription names where the identity is kept: always an OS keychain.
func IdentityStorageDescription() string {
	if usingSecurityKeychain() {
		return "the macOS Keychain (service flmnt-identity)"
	}
	return "the OS keychain (service flmnt-identity)"
}
