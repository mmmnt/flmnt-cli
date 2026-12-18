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

// ServiceUserSecrets are core's and engine's own users' passwords at the event store and at the cache, from which those
// stores create the users flmnt-core and flmnt-engine (FLMNT-ADR-013 N3 as amended 2026-12-16; founder, SQ-1, flmnt
// decision 7a7c24b4). The graph store has no roles, so its one credential stays shared. A release that predates the
// amendment declares none of them and never reads them.
var ServiceUserSecrets = []string{
	"flmnt-eventstore-core",
	"flmnt-eventstore-engine",
	"flmnt-redis-core",
	"flmnt-redis-engine",
}

// The workflow engine's (FLMNT-ADR-013 amendment of 2026-12-13, E4, E5; FLMNT-SCAF-32): its database has a password
// secret of its own name, the database and the engine each a server certificate whose key is the secret <service>-tls-key,
// and core a client certificate for the engine, CN flmnt-core, written under certs/flmnt-workflow-client/, whose key is
// the secret flmnt-workflow-client-key and reaches core through the secrets holder.
const (
	WorkflowDB        = "flmnt-workflow-db"
	Workflow          = "flmnt-workflow"
	WorkflowClient    = "flmnt-workflow-client"
	WorkflowClientKey = "flmnt-workflow-client-key"
	workflowClientCN  = "flmnt-core"
)

// servers are the services the harness CA signs a server certificate for: the stores and the workflow engine's two.
var servers = append(append([]string{}, Stores...), WorkflowDB, Workflow)

const nodeKeyPrefix = "node/"

// SecretVariable is the variable compose reads a secret from: flmnt-neo4j-tls-key is FLMNT_SECRET_NEO4J_TLS_KEY.
func SecretVariable(secret string) string {
	name := strings.TrimPrefix(secret, "flmnt-")
	return "FLMNT_SECRET_" + strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
}

// NodeSecrets are the values a start hands compose, by secret name, and the public certificates written beside the
// volumes path's data: the harness CA's, each server's and core's client certificate, whose private keys are among the
// values.
type NodeSecrets struct {
	Values map[string]string
	CACert string
	Certs  map[string]string
}

// EnsureNodeSecrets is every store's password, core's and engine's own users' at the event store and the cache, the
// workflow database's, the harness CA, each server's TLS key and certificate, and core's client certificate for the
// workflow engine with its key, each minted into ring the first time and kept after.
func EnsureNodeSecrets(ring keyring.Keyring) (NodeSecrets, error) {
	secrets := NodeSecrets{Values: map[string]string{}, Certs: map[string]string{}}
	for _, store := range append(append([]string{}, Stores...), WorkflowDB) {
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
	for _, name := range ServiceUserSecrets {
		value, err := held(ring, nodeKeyPrefix+name, func() (string, error) { return randomHex(32) })
		if err != nil {
			return NodeSecrets{}, err
		}
		secrets.Values[name] = value
	}
	ca, err := heldPair(ring, nodeKeyPrefix+"ca", mintCA)
	if err != nil {
		return NodeSecrets{}, err
	}
	secrets.CACert = ca.Cert
	for _, service := range servers {
		pair, err := heldPair(ring, nodeKeyPrefix+"tls/"+service, func() (pemPair, error) { return mintNodeCert(ca, service) })
		if err != nil {
			return NodeSecrets{}, err
		}
		secrets.Values[service+"-tls-key"] = pair.Key
		secrets.Certs[service] = pair.Cert
	}
	client, err := heldPair(ring, nodeKeyPrefix+"client/"+WorkflowClient, func() (pemPair, error) { return mintClientCert(ca, workflowClientCN) })
	if err != nil {
		return NodeSecrets{}, err
	}
	secrets.Values[WorkflowClientKey] = client.Key
	secrets.Certs[WorkflowClient] = client.Cert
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
