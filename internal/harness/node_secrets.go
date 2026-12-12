package harness

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/99designs/keyring"
)

// The node's secrets live in the OS keychain, in the identity's ring, which no logout sweeps, and reach the stack only
// through the environment of the `docker compose` process: compose's environment secret source reads each from
// FLMNT_SECRET_<NAME> and gives the container /run/secrets/<name> (FLMNT-ADR-013 N2 as amended 2026-12-12, SL-1;
// founder "agreed on all", flmnt decision ec637f96). None is written to a file.

// Stores are the baseline's three stores, each with a password secret of its own name.
var Stores = []string{"flmnt-eventstore", "flmnt-neo4j", "flmnt-redis"}

const nodeKeyPrefix = "node/"

// SecretVariable is the variable compose reads a secret from: flmnt-neo4j-tls-key is FLMNT_SECRET_NEO4J_TLS_KEY.
func SecretVariable(secret string) string {
	name := strings.TrimPrefix(secret, "flmnt-")
	return "FLMNT_SECRET_" + strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
}

// NodeSecrets are the values a start hands compose, by secret name, and the public certificates written beside the
// volumes path's data: the harness CA's, and each store's, whose private keys are among the values.
type NodeSecrets struct {
	Values map[string]string
	CACert string
	Certs  map[string]string
}

// EnsureNodeSecrets is every store's password, the harness CA and each store's TLS key and certificate, each minted
// into ring the first time and kept after.
func EnsureNodeSecrets(ring keyring.Keyring) (NodeSecrets, error) {
	secrets := NodeSecrets{Values: map[string]string{}, Certs: map[string]string{}}
	for _, store := range Stores {
		value, err := held(ring, nodeKeyPrefix+store, func() (string, error) {
			pw, err := randomHex(32)
			if err != nil {
				return "", err
			}
			if store == "flmnt-neo4j" {
				// the graph store's image reads the user before the password (NEO4J_AUTH)
				return "neo4j/" + pw, nil
			}
			return pw, nil
		})
		if err != nil {
			return NodeSecrets{}, err
		}
		secrets.Values[store] = value
	}
	ca, err := heldPair(ring, nodeKeyPrefix+"ca", mintCA)
	if err != nil {
		return NodeSecrets{}, err
	}
	secrets.CACert = ca.Cert
	for _, store := range Stores {
		pair, err := heldPair(ring, nodeKeyPrefix+"tls/"+store, func() (pemPair, error) { return mintNodeCert(ca, store) })
		if err != nil {
			return NodeSecrets{}, err
		}
		secrets.Values[store+"-tls-key"] = pair.Key
		secrets.Certs[store] = pair.Cert
	}
	return secrets, nil
}

// Env is the secrets as the compose process's environment entries.
func (s NodeSecrets) Env() []string {
	env := make([]string, 0, len(s.Values))
	for name, value := range s.Values {
		env = append(env, SecretVariable(name)+"="+value)
	}
	return env
}

// held is the ring's value under key, minted by mint and kept there when the ring holds none.
func held(ring keyring.Keyring, key string, mint func() (string, error)) (string, error) {
	item, err := ring.Get(key)
	if err == nil {
		return string(item.Data), nil
	}
	if !errors.Is(err, keyring.ErrKeyNotFound) {
		return "", fmt.Errorf("reading the node's %s from the keychain: %w", key, err)
	}
	value, err := mint()
	if err != nil {
		return "", err
	}
	if err := ring.Set(keyring.Item{Key: key, Data: []byte(value), Label: "flmnt " + key}); err != nil {
		return "", fmt.Errorf("keeping the node's %s in the keychain: %w", key, err)
	}
	return value, nil
}

func randomHex(n int) (string, error) {
	raw := make([]byte, n)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}
