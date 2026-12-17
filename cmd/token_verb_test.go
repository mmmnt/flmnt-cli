package cmd

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const testMaster = "masterHostCredentialAAAAAAAAAAAAAAAAAAAAAAAA"

// tokenDoor is a fake door answering issueConnectionToken with answer; it records each target it was asked for.
func tokenDoor(t *testing.T, answer string) *[]string {
	t.Helper()
	var targets []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if t, ok := req.Variables["t"].(string); ok {
			targets = append(targets, t)
		}
		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("FLMNT_GRAPHQL_ENDPOINT", srv.URL+"/graphql")
	return &targets
}

// runToken runs `flmnt token` with stdin, stdout a terminal or not, and the host credential stubbed.
func runToken(t *testing.T, stdin string, terminal bool) (stdout, stderr string, err error) {
	t.Helper()
	origTerm, origCred := stdoutIsTerminal, tokenHostCredential
	stdoutIsTerminal = func(*cobra.Command) bool { return terminal }
	credentialRead = false
	tokenHostCredential = func() (string, error) { credentialRead = true; return testMaster, nil }
	t.Cleanup(func() { stdoutIsTerminal, tokenHostCredential = origTerm, origCred })
	var out, errb bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&errb)
	rootCmd.SetIn(strings.NewReader(stdin))
	t.Cleanup(func() { rootCmd.SetIn(nil); rootCmd.SetOut(nil); rootCmd.SetErr(nil) })
	rootCmd.SetArgs([]string{"token"})
	err = rootCmd.Execute()
	return out.String(), errb.String(), err
}

// credentialRead says whether the last runToken read the host credential.
var credentialRead bool

const tokenAnswer = `{"data":{"issueConnectionToken":{"token":"h.c.s"}}}`

/*
Rank 213 (O-4 path 6, flmnt decision ac216ce8): a request on stdin, git-credential style, and a 60-second connection

	token on stdout, minted with client=flmnt-app for the workspace the request names.
*/
func TestTokenMintsAWorkspaceTokenForTheApp(t *testing.T) {
	targets := tokenDoor(t, tokenAnswer)
	stdout, _, err := runToken(t, "client=flmnt-app\nworkspace=6f9619ff-8b86-4d11-b42d-00c04fc964ff\n\n", false)
	if err != nil {
		t.Fatal(err)
	}
	if stdout != "token=h.c.s\n" {
		t.Fatalf("stdout = %q", stdout)
	}
	if len(*targets) != 1 || (*targets)[0] != "/h/"+testMaster+"/mcp?client=flmnt-app&workspace=6f9619ff-8b86-4d11-b42d-00c04fc964ff" {
		t.Fatalf("targets = %q", *targets)
	}
}

/* level=node asks for the node-level token, which names no workspace (FW-2). A request may end at EOF. */
func TestTokenMintsANodeLevelTokenForTheApp(t *testing.T) {
	targets := tokenDoor(t, tokenAnswer)
	stdout, _, err := runToken(t, "client=flmnt-app\nlevel=node", false)
	if err != nil || stdout != "token=h.c.s\n" {
		t.Fatalf("stdout = %q, err %v", stdout, err)
	}
	if len(*targets) != 1 || (*targets)[0] != "/h/"+testMaster+"/mcp?client=flmnt-app" {
		t.Fatalf("targets = %q", *targets)
	}
}

/* With stdout a terminal the verb refuses before it reads the request, the keychain or the door. */
func TestTokenRefusesATerminalOnStdout(t *testing.T) {
	targets := tokenDoor(t, tokenAnswer)
	stdout, stderr, err := runToken(t, "client=flmnt-app\nlevel=node\n", true)
	if err == nil || stdout != "" || len(*targets) != 0 || credentialRead {
		t.Fatalf("err %v, stdout %q, targets %q, credential read %v", err, stdout, *targets, credentialRead)
	}
	if !strings.Contains(stderr, "terminal") {
		t.Fatalf("stderr = %q", stderr)
	}
}

/* Any client but flmnt-app is refused: the verb mints for the app alone, never another tool's client id. */
func TestTokenRefusesAnyOtherClient(t *testing.T) {
	for _, req := range []string{"client=claude-code\nlevel=node\n", "client=flmnt-cli\nlevel=node\n", "level=node\n"} {
		targets := tokenDoor(t, tokenAnswer)
		stdout, _, err := runToken(t, req, false)
		if err == nil || stdout != "" || len(*targets) != 0 {
			t.Errorf("%q: err %v, stdout %q, targets %q", req, err, stdout, *targets)
		}
	}
}

/* A request that names neither a workspace id nor level=node, or both, or a key the protocol lacks, is refused. */
func TestTokenRefusesAMalformedRequest(t *testing.T) {
	for _, req := range []string{
		"client=flmnt-app\n",
		"client=flmnt-app\nworkspace=field notes\n",
		"client=flmnt-app\nlevel=node\nworkspace=6f9619ff-8b86-4d11-b42d-00c04fc964ff\n",
		"client=flmnt-app\nlevel=workspace\n",
		"client=flmnt-app\nlevel=node\nshow=master\n",
		"client=flmnt-app\nnot a pair\n",
	} {
		targets := tokenDoor(t, tokenAnswer)
		stdout, _, err := runToken(t, req, false)
		if err == nil || stdout != "" || len(*targets) != 0 {
			t.Errorf("%q: err %v, stdout %q, targets %q", req, err, stdout, *targets)
		}
	}
}

/* The master is never printed: a door refusal that echoed the target reaches stderr with the credential redacted. */
func TestTokenNeverPrintsTheMasterEvenInARefusal(t *testing.T) {
	tokenDoor(t, `{"errors":[{"message":"no connection for /h/`+testMaster+`/mcp?client=flmnt-app"}]}`)
	stdout, stderr, err := runToken(t, "client=flmnt-app\nlevel=node\n", false)
	if err == nil {
		t.Fatal("want the refusal reported")
	}
	if strings.Contains(stdout+stderr+err.Error(), testMaster) {
		t.Fatalf("the master was printed: stdout %q, stderr %q, err %v", stdout, stderr, err)
	}
}

/* The verb has no flag at all, so none can print the master. */
func TestTokenHasNoFlag(t *testing.T) {
	var flags []string
	tokenCmd.Flags().VisitAll(func(f *pflag.Flag) {
		if f.Name != "help" {
			flags = append(flags, f.Name)
		}
	})
	tokenCmd.PersistentFlags().VisitAll(func(f *pflag.Flag) {
		if f.Name != "help" {
			flags = append(flags, f.Name)
		}
	})
	if len(flags) != 0 {
		t.Fatalf("flags = %v", flags)
	}
}
