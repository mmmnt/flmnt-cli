package auth

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/99designs/keyring"
)

func fakeRunInput() (func([]byte, ...string) ([]byte, int, error), *[]string, *string) {
	var args []string
	var input string
	return func(in []byte, a ...string) ([]byte, int, error) {
		args, input = a, string(in)
		return nil, 0, nil
	}, &args, &input
}

/*
Rank 214: on macOS the keychain item is written through `security -i`, the command on stdin, so the secret is on no

	process's argument list. The secret travels as hex (-X), so no quoting can break it.
*/
func TestSecurityKeyringSetSendsTheCommandOnStdinAndNoSecretInArgv(t *testing.T) {
	runInput, args, input := fakeRunInput()
	k := securityKeyring{service: "svc", runInput: runInput}
	secret := "s3cr3t with \"quotes\"\nand a newline"
	if err := k.Set(keyring.Item{Key: "k1", Data: []byte(secret)}); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if strings.Join(*args, " ") != "-i" {
		t.Fatalf("argv = %q, want only -i", *args)
	}
	want := `add-generic-password -U -s "svc" -a "k1" -X "` + hex.EncodeToString([]byte(secret)) + "\"\n"
	if *input != want {
		t.Fatalf("stdin = %q, want %q", *input, want)
	}
}

/* The service and the account are quoted for security's own parser: a quote or a backslash in either is escaped. */
func TestSecurityKeyringSetQuotesTheServiceAndTheAccount(t *testing.T) {
	runInput, _, input := fakeRunInput()
	k := securityKeyring{service: `s"v\c`, runInput: runInput}
	if err := k.Set(keyring.Item{Key: `https://x/mcp a"b`, Data: []byte("t")}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(*input, `add-generic-password -U -s "s\"v\\c" -a "https://x/mcp a\"b" -X `) {
		t.Fatalf("stdin = %q", *input)
	}
}

/* A line break in the service or the account would end security's command early, so it is refused and nothing runs. */
func TestSecurityKeyringSetRefusesALineBreakInTheServiceOrTheAccount(t *testing.T) {
	for _, tc := range []struct{ service, key string }{{"svc", "a\nb"}, {"s\rvc", "k"}} {
		ran := false
		k := securityKeyring{service: tc.service, runInput: func([]byte, ...string) ([]byte, int, error) { ran = true; return nil, 0, nil }}
		if err := k.Set(keyring.Item{Key: tc.key, Data: []byte("t")}); err == nil || ran {
			t.Errorf("%q/%q: err %v, ran %v", tc.service, tc.key, err, ran)
		}
	}
}

/* Through a real process: the security binary sees -i alone on its argv and the command, secret as hex, on stdin. */
func TestRunSecurityInputPassesTheCommandOnStdinToTheProcess(t *testing.T) {
	dir := t.TempDir()
	argvFile, stdinFile := filepath.Join(dir, "argv"), filepath.Join(dir, "stdin")
	orig := securityBin
	t.Cleanup(func() { securityBin = orig })
	securityBin = writeScript(t, `printf '%s\n' "$@" > '`+argvFile+`'; cat > '`+stdinFile+`'`)

	k := securityKeyring{service: "svc", runInput: runSecurityInput}
	if err := k.Set(keyring.Item{Key: "k1", Data: []byte("the-secret")}); err != nil {
		t.Fatalf("Set: %v", err)
	}
	argv, _ := os.ReadFile(argvFile)
	stdin, _ := os.ReadFile(stdinFile)
	if string(argv) != "-i\n" || strings.Contains(string(argv), "the-secret") {
		t.Fatalf("argv = %q", argv)
	}
	if !strings.Contains(string(stdin), hex.EncodeToString([]byte("the-secret"))) || strings.Contains(string(stdin), "the-secret") {
		t.Fatalf("stdin = %q", stdin)
	}
}

/* security -i exits non-zero when the command it read fails, and Set reports it. */
func TestRunSecurityInputReportsAFailedCommand(t *testing.T) {
	orig := securityBin
	t.Cleanup(func() { securityBin = orig })
	securityBin = writeScript(t, "cat > /dev/null; exit 50")
	k := securityKeyring{service: "svc", runInput: runSecurityInput}
	if err := k.Set(keyring.Item{Key: "k1", Data: []byte("t")}); err == nil {
		t.Fatal("want the failure reported")
	}
}

/* The keyring the CLI opens on macOS writes through stdin. */
func TestNewSecurityKeyringWritesThroughStdin(t *testing.T) {
	if newSecurityKeyring().runInput == nil {
		t.Fatal("newSecurityKeyring has no stdin runner")
	}
}

/* The identity's ring (the host credential lives there) writes through stdin too, through the real process. */
func TestTheIdentityRingWritesThroughStdin(t *testing.T) {
	forceKeychain(t, "darwin", true)
	dir := t.TempDir()
	argvFile := filepath.Join(dir, "argv")
	securityBin = writeScript(t, `printf '%s\n' "$@" > '`+argvFile+`'; cat > /dev/null`)
	ring, err := OpenIdentityRing()
	if err != nil {
		t.Fatal(err)
	}
	if err := ring.Set(keyring.Item{Key: "host-credential", Data: []byte("the-master")}); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if argv, _ := os.ReadFile(argvFile); string(argv) != "-i\n" {
		t.Fatalf("argv = %q", argv)
	}
}
