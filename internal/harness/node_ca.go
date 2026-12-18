package harness

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"time"

	"github.com/99designs/keyring"
)

// The harness's own certificate authority (FLMNT-ADR-013, the harness CA amendment of 2026-11-13, as amended by SL-1):
// the CA, each server's RSA certificate (KurrentDB loads RSA only), naming its service and localhost, and core's client
// certificate for the workflow engine. The
// keychain holds every key and certificate; only the certificates are written, under the volumes path's certs/.

type pemPair struct {
	Cert string `json:"cert"`
	Key  string `json:"key"`
}

// certValidity is long: a node whose store certificate expired would stop serving with no act of the person's.
const certValidity = 100 * 365 * 24 * time.Hour

func heldPair(ring keyring.Keyring, key string, mint func() (pemPair, error)) (pemPair, error) {
	raw, err := held(ring, key, func() (string, error) {
		pair, err := mint()
		if err != nil {
			return "", err
		}
		b, err := json.Marshal(pair)
		return string(b), err
	})
	if err != nil {
		return pemPair{}, err
	}
	var pair pemPair
	if err := json.Unmarshal([]byte(raw), &pair); err != nil || pair.Cert == "" || pair.Key == "" {
		return pemPair{}, fmt.Errorf("the keychain's %s is not a certificate and key", key)
	}
	return pair, nil
}

func mintCA() (pemPair, error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return pemPair{}, err
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial(),
		Subject:               pkix.Name{CommonName: "flmnt harness CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(certValidity),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return pemPair{}, err
	}
	return encodePair(der, key), nil
}

func mintNodeCert(ca pemPair, service string) (pemPair, error) {
	caCert, caKey, err := decodePair(ca)
	if err != nil {
		return pemPair{}, err
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return pemPair{}, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial(),
		Subject:      pkix.Name{CommonName: service},
		DNSNames:     []string{service, "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(certValidity),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		// a node's certificate serves clients and, in a cluster, other nodes
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, caCert, &key.PublicKey, caKey)
	if err != nil {
		return pemPair{}, err
	}
	return encodePair(der, key), nil
}

// mintClientCert is a client certificate the CA signs for commonName: client authentication alone, and no name a server
// could answer to (FLMNT-ADR-013 amendment of 2026-12-13, E4; mmmnt/flmnt's xtask::certs::mint_client).
func mintClientCert(ca pemPair, commonName string) (pemPair, error) {
	caCert, caKey, err := decodePair(ca)
	if err != nil {
		return pemPair{}, err
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return pemPair{}, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial(),
		Subject:      pkix.Name{CommonName: commonName},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(certValidity),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, caCert, &key.PublicKey, caKey)
	if err != nil {
		return pemPair{}, err
	}
	return encodePair(der, key), nil
}

func serial() *big.Int {
	n, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	return n
}

func encodePair(der []byte, key *rsa.PrivateKey) pemPair {
	return pemPair{
		Cert: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		Key:  string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: mustPKCS8(key)})),
	}
}

func mustPKCS8(key *rsa.PrivateKey) []byte {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		panic(err) // an RSA key always marshals
	}
	return der
}

func decodePair(pair pemPair) (*x509.Certificate, any, error) {
	cb, _ := pem.Decode([]byte(pair.Cert))
	kb, _ := pem.Decode([]byte(pair.Key))
	if cb == nil || kb == nil {
		return nil, nil, errors.New("the keychain's harness CA is not PEM")
	}
	cert, err := x509.ParseCertificate(cb.Bytes)
	if err != nil {
		return nil, nil, err
	}
	key, err := x509.ParsePKCS8PrivateKey(kb.Bytes)
	return cert, key, err
}

// WriteCertificates writes the public certificates under the volumes path, on every start, so a certificate on disk is
// always the one whose key the keychain holds: certs/ca.crt and certs/<service>/node.crt, core's client certificate
// under certs/flmnt-workflow-client/. No key is written.
func WriteCertificates(volumes string, s NodeSecrets) error {
	files := map[string]string{filepath.Join(volumes, "certs", "ca.crt"): s.CACert}
	for store, cert := range s.Certs {
		files[filepath.Join(volumes, "certs", store, "node.crt")] = cert
	}
	for path, body := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// WorkflowDBData is the workflow database's data directory under the volumes path (FLMNT-ADR-013 amendment of
// 2026-12-13).
const WorkflowDBData = "workflow-db/data"

// StoreDirs are the stores' data and log directories under the volumes path. Each store runs as its own non-root
// user, so each is made at 0777, as flmnt's integration tier makes them (xtask/src/integration.rs): a Linux daemon
// would make a missing one as root, which the store cannot write (D1, the v2.4.0 release candidate).
var StoreDirs = []string{"eventstore/data", "eventstore/logs", "neo4j/data", "neo4j/logs", "redis"}

// MakeDataDirs makes the data directories of the baseline's services before compose runs, so the daemon never makes
// them as root: the workflow database's, which runs as the node user, mode 0700, as PostgreSQL wants its data kept from
// everyone else (one already there is left as it is), and the stores', 0777 (StoreDirs).
func MakeDataDirs(volumes string) error {
	if err := os.MkdirAll(filepath.Join(volumes, filepath.FromSlash(WorkflowDBData)), 0o700); err != nil {
		return err
	}
	for _, dir := range StoreDirs {
		path := filepath.Join(volumes, filepath.FromSlash(dir))
		if err := os.MkdirAll(path, 0o777); err != nil {
			return err
		}
		if err := os.Chmod(path, 0o777); err != nil {
			return fmt.Errorf("%s: %w (a directory a store cannot write; remove it, or give it back to this user, and run this again)", path, err)
		}
	}
	return nil
}
