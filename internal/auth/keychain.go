package auth

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/99designs/keyring"
)

// keychainService is the keychain service the CLI's login tokens live under, named as the identity's is (flmnt-identity).
// legacyKeychainService is the name an older build used; what a machine kept under it is moved on the first open
// (moveLegacyTokens), and it stays the file backend's encryption password, which is public and which every file kept
// by an older build was written under.
const (
	keychainService       = "flmnt-tokens"
	legacyKeychainService = "quorum-cli"
)

// Token fields are stored as separate keyring entries. Windows Credential
// Manager caps a single credential blob at 2560 bytes
// (CRED_MAX_CREDENTIAL_BLOB_SIZE); the combined Cognito JWT set (access +
// refresh + id) routinely exceeds that, so writing them as one JSON blob fails
// with "the stub received bad data" (RPC_X_BAD_STUB_DATA). Each token on its
// own stays well under the limit.
const (
	tokenFieldAccess  = "access_token"
	tokenFieldRefresh = "refresh_token"
	tokenFieldID      = "id_token"
)

var ErrNotFound = errors.New("no token stored for this project")

type TokenSet struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	IDToken      string `json:"id_token,omitempty"`
}

// normalizeProjectURL keys tokens by server origin (scheme://host) so the auth
// identity is shared across server-URL variants for the same host — a `/mcp`
// path or a `?workspace=<id>` query must not split the credential into separate
// entries (which silently strands a fresh login under one key while reads hit a
// stale token under another). Falls back to the raw value if it can't be parsed.
func normalizeProjectURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return raw
	}
	return u.Scheme + "://" + u.Host
}

func tokenItemKey(projectURL, field string) string {
	return projectURL + "|" + field
}

func StoreToken(projectURL string, tokens TokenSet) error {
	projectURL = normalizeProjectURL(projectURL)
	ring, err := openKeyring()
	if err != nil {
		return err
	}
	fields := []struct {
		key string
		val string
	}{
		{tokenItemKey(projectURL, tokenFieldAccess), tokens.AccessToken},
		{tokenItemKey(projectURL, tokenFieldRefresh), tokens.RefreshToken},
		{tokenItemKey(projectURL, tokenFieldID), tokens.IDToken},
	}
	for _, f := range fields {
		if f.val == "" {
			// Drop any stale value so partial sets don't linger.
			_ = ring.Remove(f.key)
			continue
		}
		if err := ring.Set(keyring.Item{Key: f.key, Data: []byte(f.val)}); err != nil {
			return err
		}
	}
	// Remove any legacy single-blob entry written by older versions.
	_ = ring.Remove(projectURL)
	return nil
}

func LoadToken(projectURL string) (TokenSet, error) {
	projectURL = normalizeProjectURL(projectURL)
	ring, err := openKeyring()
	if err != nil {
		return TokenSet{}, err
	}
	access, err := getItem(ring, tokenItemKey(projectURL, tokenFieldAccess))
	if errors.Is(err, keyring.ErrKeyNotFound) {
		// Fall back to the legacy combined-blob format.
		return loadLegacyToken(ring, projectURL)
	}
	if err != nil {
		return TokenSet{}, err
	}
	refresh, err := getItem(ring, tokenItemKey(projectURL, tokenFieldRefresh))
	if err != nil && !errors.Is(err, keyring.ErrKeyNotFound) {
		return TokenSet{}, err
	}
	id, err := getItem(ring, tokenItemKey(projectURL, tokenFieldID))
	if err != nil && !errors.Is(err, keyring.ErrKeyNotFound) {
		return TokenSet{}, err
	}
	return TokenSet{AccessToken: access, RefreshToken: refresh, IDToken: id}, nil
}

func getItem(ring keyring.Keyring, key string) (string, error) {
	item, err := ring.Get(key)
	if err != nil {
		return "", err
	}
	return string(item.Data), nil
}

func loadLegacyToken(ring keyring.Keyring, projectURL string) (TokenSet, error) {
	item, err := ring.Get(projectURL)
	if err != nil {
		if errors.Is(err, keyring.ErrKeyNotFound) {
			return TokenSet{}, ErrNotFound
		}
		return TokenSet{}, err
	}
	var t TokenSet
	if err := json.Unmarshal(item.Data, &t); err != nil {
		return TokenSet{}, err
	}
	return t, nil
}

func DeleteToken(projectURL string) error {
	projectURL = normalizeProjectURL(projectURL)
	ring, err := openKeyring()
	if err != nil {
		return err
	}
	keys := []string{
		tokenItemKey(projectURL, tokenFieldAccess),
		tokenItemKey(projectURL, tokenFieldRefresh),
		tokenItemKey(projectURL, tokenFieldID),
		projectURL, // legacy single-blob entry
	}
	for _, key := range keys {
		if err := ring.Remove(key); err != nil {
			if errors.Is(err, keyring.ErrKeyNotFound) || errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return err
		}
	}
	return nil
}

// DeleteAllTokens removes every credential the CLI has stored, for every server it was ever logged
// into, and returns the keys it removed. That includes every item still under the legacy service (removeLegacyTokens). One login at a time means a logout — or a login of the
// other kind — leaves nothing behind: not the token for a server the config no longer names, not a
// legacy single-blob entry, not the file keyring an older build wrote. That file keyring
// under the config dir holds nothing but the CLI's tokens, so it is removed whole.
func DeleteAllTokens() ([]string, error) {
	ring, err := openKeyring()
	if err != nil {
		return nil, err
	}
	keys, err := ring.Keys()
	if err != nil {
		return nil, err
	}
	var removed []string
	for _, key := range keys {
		if err := ring.Remove(key); err != nil {
			if errors.Is(err, keyring.ErrKeyNotFound) || errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return removed, err
		}
		removed = append(removed, key)
	}
	legacyRemoved, err := removeLegacyTokens()
	removed = append(removed, legacyRemoved...)
	if err != nil {
		return removed, err
	}
	if dir, derr := ConfigDir(); derr == nil {
		if err := os.RemoveAll(filepath.Join(dir, "keyring")); err != nil {
			return removed, err
		}
	}
	return removed, nil
}

// OriginsOf reduces token keys ("<origin>|<field>" or a legacy "<origin>") to their distinct
// origins, in first-seen order — what a logout reports as cleared.
func OriginsOf(keys []string) []string {
	var origins []string
	seen := map[string]bool{}
	for _, key := range keys {
		origin := key
		if i := strings.LastIndex(key, "|"); i >= 0 {
			origin = key[:i]
		}
		if origin == "" || seen[origin] {
			continue
		}
		seen[origin] = true
		origins = append(origins, origin)
	}
	return origins
}

func filePassword(string) (string, error) { return legacyKeychainService, nil }

// describeStorage is a human phrase for where the token is persisted, given the keyring backend that
// will actually be used. Release builds are CGO-free, so the macOS Keychain backend is compiled out
// and the token lands in the file backend, whose encryption password is public — the login output must say so, not claim the OS
// keychain.
func describeStorage(backend keyring.BackendType, fileDir string) string {
	if backend == keyring.FileBackend {
		if fileDir == "" {
			fileDir = "~/.flmnt/keyring"
		}
		return "a file only you can read in " + fileDir + " (mode 0600; its encryption password is in flmnt's source, so the file mode is its only protection)"
	}
	return "the OS keychain"
}

// effectiveBackend reports the first configured backend that is actually available on this
// build/platform — the one keyring.Open will select.
func effectiveBackend() keyring.BackendType {
	available := make(map[keyring.BackendType]bool)
	for _, b := range keyring.AvailableBackends() {
		available[b] = true
	}
	for _, b := range keychainConfig().AllowedBackends {
		if available[b] {
			return b
		}
	}
	return keyring.FileBackend
}

// goosForKeychain names the platform for keychain selection; a var so tests can force either path.
var goosForKeychain = runtime.GOOS

// usingSecurityKeychain reports whether the token store should shell to the macOS `security` CLI
// (a real login-Keychain backend) instead of keyring.Open. True only on darwin where the binary
// exists — every release build is CGO-free, so this is the only path to the real Keychain on macOS.
func usingSecurityKeychain() bool {
	if goosForKeychain != "darwin" {
		return false
	}
	_, err := os.Stat(securityBin)
	return err == nil
}

// StorageDescription names where SaveToken/LoadToken persist the token on this build/platform.
func StorageDescription() string {
	if usingSecurityKeychain() {
		return "the macOS Keychain"
	}
	fileDir := ""
	if dir, err := ConfigDir(); err == nil {
		fileDir = filepath.Join(dir, "keyring")
	}
	return describeStorage(effectiveBackend(), fileDir)
}

func keychainConfig() keyring.Config {
	fileDir := ""
	if dir, err := ConfigDir(); err == nil {
		fileDir = filepath.Join(dir, "keyring")
	}
	return keyring.Config{
		ServiceName: keychainService,
		AllowedBackends: []keyring.BackendType{
			keyring.KeychainBackend,      // macOS Keychain (requires CGO)
			keyring.WinCredBackend,       // Windows Credential Manager
			keyring.SecretServiceBackend, // Linux Secret Service (D-Bus)
			keyring.FileBackend,          // last-resort fallback (CGO-free builds, headless, CI)
		},
		FileDir:          fileDir,
		FilePasswordFunc: filePassword,
	}
}

// OpenTokenRing opens the token ring: a var so another package's tests hold it in memory, off the real keychain.
var OpenTokenRing = openTokenRing

var openKeyring = func() (keyring.Keyring, error) { return OpenTokenRing() }

// openTokenBackend opens the token ring itself: the macOS keychain through `security`, else keyring.Open.
var openTokenBackend = func() (keyring.Keyring, error) {
	if usingSecurityKeychain() {
		return newSecurityKeyring(), nil
	}
	return keyring.Open(keychainConfig())
}

// openTokenRing opens the token ring and, once per machine, moves into it what an older build kept under the legacy
// service (moveLegacyTokens).
func openTokenRing() (keyring.Keyring, error) {
	ring, err := openTokenBackend()
	if err != nil {
		return nil, err
	}
	return ring, moveLegacyTokens(ring)
}
