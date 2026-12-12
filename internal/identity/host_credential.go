package identity

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"

	"github.com/99designs/keyring"
)

// The host credential (FLMNT-ADR-011, amendment of 2026-11-12; contracts/provenance/host-credential.schema.json): 32
// random bytes, base64url without padding, which the CLI presents at /h/<credential>/ for the host's own requests
// (MR-19). It lives in the identity's keyring under its own key, the service no logout sweeps, and never in a file
// (HA-1, flmnt decision fecb5495). The node holds only its SHA-256.
const hostCredentialKey = "host-credential"

// ErrNoHostCredential: the machine holds no host credential yet.
var ErrNoHostCredential = errors.New("no host credential is held on this machine (run `flmnt login --local`)")

// HostCredential is the held host credential.
func HostCredential() (string, error) {
	ring, err := OpenRing()
	if err != nil {
		return "", err
	}
	item, err := ring.Get(hostCredentialKey)
	if errors.Is(err, keyring.ErrKeyNotFound) {
		return "", ErrNoHostCredential
	}
	if err != nil {
		return "", err
	}
	return string(item.Data), nil
}

// EnsureHostCredential is the held host credential, minted into the keyring when none is held.
func EnsureHostCredential() (cred string, minted bool, err error) {
	cred, err = HostCredential()
	if err == nil {
		return cred, false, nil
	}
	if !errors.Is(err, ErrNoHostCredential) {
		return "", false, err
	}
	cred, err = mintHostCredential()
	return cred, err == nil, err
}

func mintHostCredential() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	cred := base64.RawURLEncoding.EncodeToString(raw)
	ring, err := OpenRing()
	if err != nil {
		return "", err
	}
	if err := ring.Set(keyring.Item{Key: hostCredentialKey, Data: []byte(cred), Label: "flmnt host credential"}); err != nil {
		return "", fmt.Errorf("keeping the host credential in the keychain: %w", err)
	}
	return cred, nil
}

// RotateHostCredential replaces the held host credential in the keyring with a new one.
func RotateHostCredential() (string, error) {
	return mintHostCredential()
}
