package cmd

import (
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// envStub is a docker that writes each FLMNT_SECRET_ variable it was given to a file of that name under
// $FAKE_ENV_DUMP, for every call, and prints its arguments.
const envStub = `#!/bin/sh
[ "$1" = version ] && { echo 29.0.0; exit 0; }
for v in $(env | sed -n -e 's/^\(FLMNT_SECRET_[A-Z0-9_]*\)=.*/\1/p' -e 's/^\(FLMNT_[UG]ID\)=.*/\1/p'); do printenv "$v" > "$FAKE_ENV_DUMP/$v"; done
echo "$FLMNT_VOLUMES|$*"
`

// composeEnv makes the stub docker record the secrets each compose call is handed, and returns where they land.
func composeEnv(t *testing.T) string {
	t.Helper()
	stub := dockerStub
	dockerStub = envStub
	t.Cleanup(func() { dockerStub = stub })
	dump := t.TempDir()
	t.Setenv("FAKE_ENV_DUMP", dump)
	return dump
}

func handed(t *testing.T, dump string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dump)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, e := range entries {
		raw, err := os.ReadFile(filepath.Join(dump, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		got[e.Name()] = strings.TrimSuffix(string(raw), "\n")
	}
	return got
}

func TestLocalUpHandsComposeEachStoresPasswordFromTheKeychainMintedOnce(t *testing.T) {
	stubIdentityRing(t)
	cfg := `{"compose_files":["compose.yaml"],"volumes_path":"` + t.TempDir() + `"}`
	dump := composeEnv(t)
	if _, _, err := runLocalHarness(t, cfg, "up"); err != nil {
		t.Fatal(err)
	}
	first := handed(t, dump)
	for _, v := range []string{"FLMNT_SECRET_EVENTSTORE", "FLMNT_SECRET_NEO4J", "FLMNT_SECRET_REDIS"} {
		if len(first[v]) < 32 {
			t.Fatalf("compose was handed %s=%q, want a minted password", v, first[v])
		}
	}
	dump = composeEnv(t)
	if _, _, err := runLocalHarness(t, cfg, "up"); err != nil {
		t.Fatal(err)
	}
	again := handed(t, dump)
	for _, v := range []string{"FLMNT_SECRET_EVENTSTORE", "FLMNT_SECRET_NEO4J", "FLMNT_SECRET_REDIS"} {
		if again[v] != first[v] {
			t.Fatalf("%s changed between two starts: the keychain's value was not kept", v)
		}
	}
}

func TestTheGraphStoresSecretNamesItsUserBeforeThePassword(t *testing.T) {
	dump := composeEnv(t)
	if _, _, err := runLocalHarness(t, `{"compose_files":["compose.yaml"],"volumes_path":"`+t.TempDir()+`"}`, "up"); err != nil {
		t.Fatal(err)
	}
	got := handed(t, dump)["FLMNT_SECRET_NEO4J"]
	if !strings.HasPrefix(got, "neo4j/") || len(got) < len("neo4j/")+32 {
		t.Fatalf("FLMNT_SECRET_NEO4J=%q, want neo4j/<password>, as the image reads NEO4J_AUTH", got)
	}
}

func TestLocalUpHandsEachStoresTLSKeyForTheCertificateItWritesSignedByTheNodesCA(t *testing.T) {
	volumes := t.TempDir()
	dump := composeEnv(t)
	if _, _, err := runLocalHarness(t, `{"compose_files":["compose.yaml"],"volumes_path":"`+volumes+`"}`, "up"); err != nil {
		t.Fatal(err)
	}
	got := handed(t, dump)
	roots := x509.NewCertPool()
	caPEM, err := os.ReadFile(filepath.Join(volumes, "certs", "ca.crt"))
	if err != nil || !roots.AppendCertsFromPEM(caPEM) {
		t.Fatalf("no CA certificate at certs/ca.crt: %v", err)
	}
	for _, store := range []string{"flmnt-eventstore", "flmnt-neo4j", "flmnt-redis"} {
		crtPEM, err := os.ReadFile(filepath.Join(volumes, "certs", store, "node.crt"))
		if err != nil {
			t.Fatal(err)
		}
		block, _ := pem.Decode(crtPEM)
		crt, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{store, "localhost"} {
			if _, err := crt.Verify(x509.VerifyOptions{DNSName: name, Roots: roots}); err != nil {
				t.Fatalf("%s's certificate does not verify for %s under the node's CA: %v", store, name, err)
			}
		}
		variable := "FLMNT_SECRET_" + strings.ToUpper(strings.ReplaceAll(strings.TrimPrefix(store, "flmnt-"), "-", "_")) + "_TLS_KEY"
		if _, err := tls.X509KeyPair(crtPEM, []byte(got[variable])); err != nil {
			t.Fatalf("%s is not the key for %s's certificate: %v", variable, store, err)
		}
		if _, ok := crt.PublicKey.(*rsa.PublicKey); !ok {
			t.Fatalf("%s's key is %T; the event store loads RSA only", store, crt.PublicKey)
		}
		if matches, _ := filepath.Glob(filepath.Join(volumes, "certs", store, "*.key")); len(matches) > 0 {
			t.Fatalf("a key was written to a file: %v", matches)
		}
	}
}

func TestEveryLocalCommandHandsComposeTheSameSecretsFromTheKeychain(t *testing.T) {
	stubIdentityRing(t)
	cfg := `{"compose_files":["compose.yaml"],"volumes_path":"` + t.TempDir() + `"}`
	var first map[string]string
	for _, args := range [][]string{{"up"}, {"status"}, {"down"}, {"compose", "start"}} {
		dump := composeEnv(t)
		if _, _, err := runLocalHarness(t, cfg, args...); err != nil {
			t.Fatalf("local %v: %v", args, err)
		}
		got := handed(t, dump)
		if got["FLMNT_SECRET_REDIS"] == "" || got["FLMNT_SECRET_REDIS_TLS_KEY"] == "" {
			t.Fatalf("local %v handed compose no secrets: %v", args, got)
		}
		if first == nil {
			first = got
		} else if got["FLMNT_SECRET_REDIS"] != first["FLMNT_SECRET_REDIS"] || got["FLMNT_SECRET_REDIS_TLS_KEY"] != first["FLMNT_SECRET_REDIS_TLS_KEY"] {
			t.Fatalf("local %v handed other secrets than local up", args)
		}
	}
}

// The node user's ids reach compose, which flmnt's release needs for its own services and the secrets holder's volumes
// (ADR-013 P3; SL-1 as amended, option B, flmnt decision 228bdd51); a value the environment declares is kept.
func TestLocalUpHandsComposeTheNodeUsersOwnIdsUnlessDeclared(t *testing.T) {
	cfg := `{"compose_files":["compose.yaml"],"volumes_path":"` + t.TempDir() + `"}`
	t.Setenv("FLMNT_UID", "")
	t.Setenv("FLMNT_GID", "")
	dump := composeEnv(t)
	if _, _, err := runLocalHarness(t, cfg, "up"); err != nil {
		t.Fatal(err)
	}
	got := handed(t, dump)
	if got["FLMNT_UID"] != strconv.Itoa(os.Getuid()) || got["FLMNT_GID"] != strconv.Itoa(os.Getgid()) {
		t.Fatalf("compose was handed FLMNT_UID=%q FLMNT_GID=%q", got["FLMNT_UID"], got["FLMNT_GID"])
	}
	t.Setenv("FLMNT_UID", "4242")
	t.Setenv("FLMNT_GID", "4343")
	dump = composeEnv(t)
	if _, _, err := runLocalHarness(t, cfg, "up"); err != nil {
		t.Fatal(err)
	}
	got = handed(t, dump)
	if got["FLMNT_UID"] != "4242" || got["FLMNT_GID"] != "4343" {
		t.Fatalf("the declared ids were not kept: FLMNT_UID=%q FLMNT_GID=%q", got["FLMNT_UID"], got["FLMNT_GID"])
	}
}

// The workflow engine's secrets (FLMNT-ADR-013 amendment of 2026-12-13, E4, E5; FLMNT-SCAF-32): its database's
// password, the TLS keys of the database's and the engine's server certificates, and the key of core's client
// certificate, each minted once into the keychain and handed to compose alone; only the certificates are written.
func TestLocalUpHandsComposeTheWorkflowEnginesSecretsForTheCertificatesItWrites(t *testing.T) {
	stubIdentityRing(t)
	volumes := t.TempDir()
	cfg := `{"compose_files":["compose.yaml"],"volumes_path":"` + volumes + `"}`
	dump := composeEnv(t)
	if _, _, err := runLocalHarness(t, cfg, "up"); err != nil {
		t.Fatal(err)
	}
	got := handed(t, dump)
	if len(got["FLMNT_SECRET_WORKFLOW_DB"]) < 32 {
		t.Fatalf("compose was handed no minted password for the workflow database (%d chars)", len(got["FLMNT_SECRET_WORKFLOW_DB"]))
	}
	roots := x509.NewCertPool()
	caPEM, err := os.ReadFile(filepath.Join(volumes, "certs", "ca.crt"))
	if err != nil || !roots.AppendCertsFromPEM(caPEM) {
		t.Fatalf("no CA certificate at certs/ca.crt: %v", err)
	}
	certOf := func(dir string) (*x509.Certificate, []byte) {
		t.Helper()
		crtPEM, err := os.ReadFile(filepath.Join(volumes, "certs", dir, "node.crt"))
		if err != nil {
			t.Fatal(err)
		}
		block, _ := pem.Decode(crtPEM)
		crt, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			t.Fatal(err)
		}
		if matches, _ := filepath.Glob(filepath.Join(volumes, "certs", dir, "*.key")); len(matches) > 0 {
			t.Fatalf("a key was written to a file: %v", matches)
		}
		return crt, crtPEM
	}
	for service, variable := range map[string]string{
		"flmnt-workflow-db": "FLMNT_SECRET_WORKFLOW_DB_TLS_KEY",
		"flmnt-workflow":    "FLMNT_SECRET_WORKFLOW_TLS_KEY",
	} {
		crt, crtPEM := certOf(service)
		for _, name := range []string{service, "localhost"} {
			if _, err := crt.Verify(x509.VerifyOptions{DNSName: name, Roots: roots}); err != nil {
				t.Fatalf("%s's certificate does not verify for %s under the node's CA: %v", service, name, err)
			}
		}
		if _, err := tls.X509KeyPair(crtPEM, []byte(got[variable])); err != nil {
			t.Fatalf("%s is not the key for %s's certificate: %v", variable, service, err)
		}
	}
	client, clientPEM := certOf("flmnt-workflow-client")
	if client.Subject.CommonName != "flmnt-core" || len(client.DNSNames) > 0 || len(client.IPAddresses) > 0 {
		t.Fatalf("core's client certificate names %q with SANs %v %v; want CN flmnt-core and no name a server answers to", client.Subject.CommonName, client.DNSNames, client.IPAddresses)
	}
	if len(client.ExtKeyUsage) != 1 || client.ExtKeyUsage[0] != x509.ExtKeyUsageClientAuth {
		t.Fatalf("core's client certificate's extended key usage is %v; want client authentication alone", client.ExtKeyUsage)
	}
	if _, err := client.Verify(x509.VerifyOptions{Roots: roots, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err != nil {
		t.Fatalf("core's client certificate does not verify under the node's CA: %v", err)
	}
	if _, err := tls.X509KeyPair(clientPEM, []byte(got["FLMNT_SECRET_WORKFLOW_CLIENT_KEY"])); err != nil {
		t.Fatalf("FLMNT_SECRET_WORKFLOW_CLIENT_KEY is not the key for core's client certificate: %v", err)
	}
	dump = composeEnv(t)
	if _, _, err := runLocalHarness(t, cfg, "status"); err != nil {
		t.Fatal(err)
	}
	again := handed(t, dump)
	for _, v := range []string{"FLMNT_SECRET_WORKFLOW_DB", "FLMNT_SECRET_WORKFLOW_DB_TLS_KEY", "FLMNT_SECRET_WORKFLOW_TLS_KEY", "FLMNT_SECRET_WORKFLOW_CLIENT_KEY"} {
		if again[v] != got[v] {
			t.Fatalf("%s changed between two calls: the keychain's value was not kept", v)
		}
	}
}

// The workflow database runs as the node user, so its data directory is made under the volumes path before compose
// runs, never left for the daemon to make as root (FLMNT-ADR-013 amendment of 2026-12-13).
func TestLocalUpMakesTheWorkflowDatabasesDataDirectoryUnderTheVolumesPath(t *testing.T) {
	volumes := t.TempDir()
	composeEnv(t)
	if _, _, err := runLocalHarness(t, `{"compose_files":["compose.yaml"],"volumes_path":"`+volumes+`"}`, "up"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(volumes, "workflow-db", "data"))
	if err != nil || !info.IsDir() {
		t.Fatalf("no workflow-db/data under the volumes path: %v", err)
	}
	if mode := info.Mode().Perm(); mode&0o077 != 0 {
		t.Fatalf("workflow-db/data is mode %o; only the node user reads it", mode)
	}
}

// D1 (v2.4.0 release candidate): the stores run as their own non-root users, so their data and log directories are
// made under the volumes path before compose runs, at 0777 as flmnt's own integration tier makes them
// (xtask/src/integration.rs). Left to a Linux daemon they are made as root, and redis exits on "Can't open or create
// append-only dir: Permission denied".
func TestLocalUpMakesTheStoresDirectoriesUnderTheVolumesPathForTheirNonRootUsers(t *testing.T) {
	volumes := t.TempDir()
	if err := os.MkdirAll(filepath.Join(volumes, "redis"), 0o700); err != nil {
		t.Fatal(err)
	}
	composeEnv(t)
	if _, _, err := runLocalHarness(t, `{"compose_files":["compose.yaml"],"volumes_path":"`+volumes+`"}`, "up"); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"eventstore/data", "eventstore/logs", "neo4j/data", "neo4j/logs", "redis"} {
		info, err := os.Stat(filepath.Join(volumes, filepath.FromSlash(dir)))
		if err != nil || !info.IsDir() {
			t.Fatalf("no %s under the volumes path: %v", dir, err)
		}
		if mode := info.Mode().Perm(); mode != 0o777 {
			t.Fatalf("%s is mode %o, want 0777", dir, mode)
		}
	}
}
