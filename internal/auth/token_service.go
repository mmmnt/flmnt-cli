package auth

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/99designs/keyring"
)

// tokenServiceMoved marks, under ~/.flmnt, that this machine's legacy token service has been read: the move runs once.
const tokenServiceMoved = "token-service-moved"

// tokenNotices is where a copy left under the legacy service is named.
var tokenNotices io.Writer = os.Stderr

// openLegacyTokenRing opens the OS keychain under the legacy service. The file backend is not among its backends: a
// file ring is a folder, not a service, and its items are read as they are.
var openLegacyTokenRing = openLegacyTokenRingDefault

func openLegacyTokenRingDefault() (keyring.Keyring, error) {
	if usingSecurityKeychain() {
		return newSecurityKeyringFor(legacyKeychainService), nil
	}
	cfg := keychainConfig()
	var backends []keyring.BackendType
	for _, b := range cfg.AllowedBackends {
		if b != keyring.FileBackend {
			backends = append(backends, b)
		}
	}
	return openBackends(keyring.Config{ServiceName: legacyKeychainService, AllowedBackends: backends})
}

// moveLegacyTokens moves what an older build kept under the legacy service into ring, once per machine. An item ring
// already holds is never overwritten: a legacy copy with the same bytes is removed, and one that differs stays and is
// named on stderr (its service and key, never its value). With no OS keychain to read, nothing is moved and the move
// is tried again next time.
func moveLegacyTokens(ring keyring.Keyring) error {
	dir, err := ConfigDir()
	if err != nil {
		return err
	}
	marker := filepath.Join(dir, tokenServiceMoved)
	if _, err := os.Stat(marker); err == nil {
		return nil
	}
	legacy, err := openLegacyTokenRing()
	if err != nil {
		return nil
	}
	keys, err := legacy.Keys()
	if err != nil {
		return nil
	}
	for _, key := range keys {
		item, err := legacy.Get(key)
		if err != nil {
			return err
		}
		held, err := ring.Get(key)
		switch {
		case err == nil && bytes.Equal(held.Data, item.Data):
		case err == nil:
			fmt.Fprintf(tokenNotices, "flmnt: the keychain service %s holds %q, which differs from the copy under %s; the %s copy is in use, and the other can be inspected and deleted\n", legacyKeychainService, key, keychainService, keychainService)
			continue
		case !errors.Is(err, keyring.ErrKeyNotFound):
			return err
		default:
			if err := ring.Set(keyring.Item{Key: key, Data: item.Data, Label: item.Label}); err != nil {
				return err
			}
		}
		if err := legacy.Remove(key); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(marker, nil, 0o600)
}

// removeLegacyTokens removes every item still under the legacy service, a differing copy the move left there included,
// so a logout leaves no token under either name. With no OS keychain to open there is nothing there to remove.
func removeLegacyTokens() ([]string, error) {
	legacy, err := openLegacyTokenRing()
	if err != nil {
		return nil, nil
	}
	keys, err := legacy.Keys()
	if err != nil {
		return nil, err
	}
	var removed []string
	for _, key := range keys {
		if err := legacy.Remove(key); err != nil {
			if errors.Is(err, keyring.ErrKeyNotFound) || errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return removed, err
		}
		removed = append(removed, key)
	}
	return removed, nil
}
