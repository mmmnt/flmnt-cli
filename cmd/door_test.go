package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/mmmnt/flmnt-cli/v2/internal/auth"
	"github.com/mmmnt/flmnt-cli/v2/internal/door"
	"github.com/mmmnt/flmnt-cli/v2/internal/identity"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

type doorSent struct {
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables"`
	Auth      string         `json:"-"`
}

// tokenSends holds, per fake router, the issueConnectionToken requests it answered itself (MR-19): every operation
// a door verb sends is preceded by one, answered `token-<n>`, and they are kept apart from the operations a test
// scripts bodies for.
var tokenSends = map[string]*[]doorSent{}

// tokenRefusals holds, per fake router, the answer it gives every issueConnectionToken in place of a token.
var tokenRefusals = map[string]string{}

// sseHang is a scripted body: an event stream held open with no payload, as a run that has not ended is.
const sseHang = "<hang>"

// sseHung holds, per fake router, a channel closed once a subscription is held open on sseHang.
var sseHung = map[string]chan struct{}{}

// fakeRouter answers each request with the next body (the last one repeats) and records what it got.
func fakeRouter(t *testing.T, bodies ...string) (string, *[]doorSent) {
	t.Helper()
	var mu sync.Mutex
	var got []doorSent
	var tokens []doorSent
	var self string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var s doorSent
		_ = json.NewDecoder(r.Body).Decode(&s)
		s.Auth = r.Header.Get("Authorization")
		mu.Lock()
		if strings.Contains(s.Query, "issueConnectionToken") {
			tokens = append(tokens, s)
			n := len(tokens)
			mu.Unlock()
			if refusal, ok := tokenRefusals[self]; ok {
				_, _ = io.WriteString(w, refusal)
				return
			}
			_, _ = io.WriteString(w, fmt.Sprintf(`{"data":{"issueConnectionToken":{"token":"token-%d"}}}`, n))
			return
		}
		body := bodies[min(len(got), len(bodies)-1)]
		got = append(got, s)
		mu.Unlock()
		// A body that is an event stream is answered as one, the way the router answers a subscription (rank 204);
		// sseHang holds the stream open, saying nothing more, until the client goes.
		if strings.HasPrefix(body, "event:") || strings.HasPrefix(body, ":") || body == sseHang {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			if body == sseHang {
				_, _ = io.WriteString(w, ":keep-alive\n\n")
				w.(http.Flusher).Flush()
				if hung := sseHung[self]; hung != nil {
					close(hung)
				}
				<-r.Context().Done()
				return
			}
		}
		_, _ = io.WriteString(w, body)
	}))
	self = srv.URL + "/graphql"
	tokenSends[srv.URL+"/graphql"] = &tokens
	t.Cleanup(srv.Close)
	return srv.URL + "/graphql", &got
}

func resetFlags(c *cobra.Command) {
	c.Flags().VisitAll(func(f *pflag.Flag) {
		if sv, ok := f.Value.(pflag.SliceValue); ok {
			_ = sv.Replace(nil)
		} else {
			_ = f.Value.Set(f.DefValue)
		}
		f.Changed = false
	})
	for _, sub := range c.Commands() {
		resetFlags(sub)
	}
}

// doorProjectID is the checkout's project_id runDoorVerb declares: the workspace a door verb's token names when the
// verb names none (HA-2, 165cbdce).
const doorProjectID = "a3bb189e-8bf9-4888-9912-ace4e6543002"

// runDoorVerb runs `flmnt <args>` in an empty HOME and a checkout declaring doorProjectID, with a host credential held
// in an in-memory keyring (HA-1), so no real checkout, login or keychain leaks in.
func runDoorVerb(t *testing.T, stdin string, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	return runDoorVerbWith(t, nil, stdin, args...)
}

// runDoorVerbWith is runDoorVerb with prep run in the checkout, after it is set up and before the verb runs.
func runDoorVerbWith(t *testing.T, prep func(dir string), stdin string, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	stubIdentityRing(t)
	if _, _, err := identity.EnsureHostCredential(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Chdir(dir)
	writeFile(t, filepath.Join(dir, ".flmnt.json"), `{"project_id":"`+doorProjectID+`"}`)
	if prep != nil {
		prep(dir)
	}
	t.Setenv("FLMNT_GRAPHQL_ENDPOINT", "")
	t.Setenv("FILAMENT_GRAPHQL_ENDPOINT", "")
	t.Setenv("FLMNT_SERVER_URL", "")
	t.Setenv("QUORUM_SERVER_URL", "")
	resetFlags(rootCmd)
	var out, errb bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&errb)
	rootCmd.SetIn(strings.NewReader(stdin))
	rootCmd.SetArgs(args)
	err = rootCmd.Execute()
	rootCmd.SetIn(nil)
	return out.String(), errb.String(), err
}

const (
	lookupLabBook = `{"data":{"workspaceLookup":{"id":"6f9619ff-8b86-4d11-b42d-00c04fc964ff","name":"lab book","by":"local_a","at":"t"}}}`
	inviteMinted  = `{"data":{"createInvite":{"status":201,"inviteId":"47526757-130f-4f52-981c-e1ff0e4ae394","code":"QQBK4-9HFXD-Q9AA7-FWCSV"}}}`
	inviteRepeat  = `{"data":{"createInvite":{"status":200,"inviteId":"47526757-130f-4f52-981c-e1ff0e4ae394","code":null}}}`
	notFound      = `{"data":null,"errors":[{"message":"WORKSPACE_NOT_FOUND","extensions":{"code":"WORKSPACE_NOT_FOUND","detail":"no live workspace is named lab book","remedy":"name a live workspace, or list them with flmnt workspace list","status":404,"context":"Workspaces","details":{"workspace":"lab book"}}}]}`
)

func TestInvitePrintsTheCodeOnce(t *testing.T) {
	endpoint, got := fakeRouter(t, lookupLabBook, inviteMinted)
	out, stderr, err := runDoorVerb(t, "", "connection", "invite", "--workspace", "lab book", "--role", "write", "--graphql-endpoint", endpoint)
	if err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	for _, want := range []string{"Invite 47526757-130f-4f52-981c-e1ff0e4ae394 for lab book, role write.", "Code: QQBK4-9HFXD-Q9AA7-FWCSV", "shown only now"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	if len(*got) != 2 || !strings.Contains((*got)[0].Query, "workspaceLookup") || (*got)[1].Variables["w"] != "6f9619ff-8b86-4d11-b42d-00c04fc964ff" {
		t.Fatalf("sent: %+v", *got)
	}
}

func TestARepeatedInvitePrintsAlreadyIssued(t *testing.T) {
	endpoint, _ := fakeRouter(t, lookupLabBook, inviteRepeat)
	out, _, err := runDoorVerb(t, "", "connection", "invite", "--workspace", "lab book", "--graphql-endpoint", endpoint)
	if err != nil || !strings.Contains(out, "already issued") || strings.Contains(out, "Code:") {
		t.Fatalf("%v:\n%s", err, out)
	}
}

func TestInviteJSONIsTheDoorsAnswer(t *testing.T) {
	endpoint, _ := fakeRouter(t, lookupLabBook, inviteMinted)
	out, _, err := runDoorVerb(t, "", "connection", "invite", "--workspace", "lab book", "--json", "--graphql-endpoint", endpoint)
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(out), &v); err != nil || v["status"] != float64(201) || v["code"] != "QQBK4-9HFXD-Q9AA7-FWCSV" {
		t.Fatalf("%v: %s", err, out)
	}
}

func TestARefusalIsRenderedOnStderrWithItsRemedyAndExitsNonZero(t *testing.T) {
	endpoint, got := fakeRouter(t, notFound)
	out, stderr, err := runDoorVerb(t, "", "connection", "invite", "--workspace", "lab book", "--graphql-endpoint", endpoint)
	if !errors.Is(err, errReported) {
		t.Fatalf("expected the refusal to fail the command, got %v", err)
	}
	if out != "" {
		t.Fatalf("stdout must be empty on a refusal: %q", out)
	}
	want := "WORKSPACE_NOT_FOUND: no live workspace is named lab book\nremedy: name a live workspace, or list them with flmnt workspace list\n"
	if stderr != want {
		t.Fatalf("stderr:\n%q\nwant\n%q", stderr, want)
	}
	if len(*got) != 1 {
		t.Fatalf("nothing is sent after a refused lookup: %d sends", len(*got))
	}
}

func TestARefusalUnderJSONIsItsExtensionsObject(t *testing.T) {
	endpoint, _ := fakeRouter(t, notFound)
	_, stderr, err := runDoorVerb(t, "", "connection", "invite", "--workspace", "lab book", "--json", "--graphql-endpoint", endpoint)
	if !errors.Is(err, errReported) {
		t.Fatal(err)
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(stderr), &v); err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	if v["code"] != "WORKSPACE_NOT_FOUND" || v["status"] != float64(404) || v["context"] != "Workspaces" || v["remedy"] == "" {
		t.Fatalf("extensions: %+v", v)
	}
	if d, _ := v["details"].(map[string]any); d["workspace"] != "lab book" {
		t.Fatalf("details: %+v", v["details"])
	}
}

func TestADoorVerbRefusesAnEndpointOffThisMachineBeforeSendingAnything(t *testing.T) {
	_, stderr, err := runDoorVerb(t, "", "connection", "invite", "--workspace", "lab book", "--graphql-endpoint", "https://flmnt.example/graphql")
	if !errors.Is(err, errReported) || !strings.Contains(stderr, "loopback only") {
		t.Fatalf("%v: %s", err, stderr)
	}
}

func TestTheDoorEndpointComesFromTheCheckout(t *testing.T) {
	endpoint, got := fakeRouter(t, lookupLabBook, inviteMinted)
	stubIdentityRing(t)
	if _, _, err := identity.EnsureHostCredential(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Chdir(dir)
	writeFile(t, dir+"/.flmnt.json", `{"project_id":"`+doorProjectID+`","local_graphql_endpoint":"`+endpoint+`"}`)
	resetFlags(rootCmd)
	var out, errb bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&errb)
	rootCmd.SetArgs([]string{"connection", "invite", "--workspace", "lab book"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("%v: %s", err, errb.String())
	}
	if len(*got) != 2 {
		t.Fatalf("the checkout's endpoint was not used: %d sends", len(*got))
	}
}

func TestNoFlmntAnsweringSaysNotConnected(t *testing.T) {
	_, stderr, err := runDoorVerb(t, "", "connection", "invite", "--workspace", "lab book", "--graphql-endpoint", "http://127.0.0.1:1/graphql")
	if !errors.Is(err, errReported) || !strings.HasPrefix(stderr, "FLMNT_NOT_CONNECTED: no flmnt answered on this machine") {
		t.Fatalf("%v: %s", err, stderr)
	}
}

func TestInviteNeedsAWorkspace(t *testing.T) {
	endpoint, got := fakeRouter(t, lookupLabBook)
	_, stderr, err := runDoorVerb(t, "", "connection", "invite", "--graphql-endpoint", endpoint)
	if !errors.Is(err, errReported) || !strings.Contains(stderr, "--workspace") || len(*got) != 0 {
		t.Fatalf("%v: %s (%d sends)", err, stderr, len(*got))
	}
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// noCheckout removes the checkout runDoorVerb declares: the verb then runs with no project_id.
func noCheckout(dir string) { _ = os.Remove(filepath.Join(dir, ".flmnt.json")) }

func TestADoorVerbFirstIssuesItsConnectionTokenWithTheHostCredential(t *testing.T) {
	endpoint, got := fakeRouter(t, `{"data":{"listConnections":{"people":[]}}}`)
	if _, stderr, err := runDoorVerb(t, "", "connection", "list", "--graphql-endpoint", endpoint); err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	cred, _ := identity.HostCredential()
	tokens := *tokenSends[endpoint]
	if len(tokens) != 1 || len(*got) != 1 || tokens[0].Query != door.Documents()["issueConnectionToken"] || tokens[0].Auth != "" {
		t.Fatalf("token requests %+v, operations %d", tokens, len(*got))
	}
	v := tokens[0].Variables
	h, _ := v["h"].(map[string]any)
	if v["t"] != "/h/"+cred+"/mcp?client=flmnt-cli&workspace="+doorProjectID || len(h) != 1 || h["Host"] != "127.0.0.1:8000" || len(v) != 2 {
		t.Fatalf("variables: %+v", v)
	}
}

func TestADoorOperationCarriesItsConnectionTokenAsTheBearer(t *testing.T) {
	endpoint, got := fakeRouter(t, `{"data":{"listConnections":{"people":[]}}}`)
	if _, stderr, err := runDoorVerb(t, "", "connection", "list", "--graphql-endpoint", endpoint); err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	if (*got)[0].Auth != "Bearer token-1" {
		t.Fatalf("Authorization sent: %q", (*got)[0].Auth)
	}
}

func TestEachDoorOperationGetsItsOwnConnectionToken(t *testing.T) {
	endpoint, got := fakeRouter(t, listTwoPeople, `{"data":{"changeRole":{"status":201}}}`)
	if _, stderr, err := runDoorVerb(t, "", "connection", "role", "i1", "write", "--graphql-endpoint", endpoint); err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	if len(*tokenSends[endpoint]) != 2 || len(*got) != 2 || (*got)[0].Auth != "Bearer token-1" || (*got)[1].Auth != "Bearer token-2" {
		t.Fatalf("%d tokens for %d operations: %q, %q", len(*tokenSends[endpoint]), len(*got), (*got)[0].Auth, (*got)[1].Auth)
	}
}

func TestAWorkspaceIDIsTakenAsTheIDWithNoLookup(t *testing.T) {
	const id = "6f9619ff-8b86-4d11-b42d-00c04fc964ff"
	endpoint, got := fakeRouter(t, progressShown)
	if _, stderr, err := runDoorVerb(t, "", "local", "progress", "--workspace", id, "--graphql-endpoint", endpoint); err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	if len(*got) != 1 || strings.Contains((*got)[0].Query, "workspaceLookup") || (*got)[0].Variables["w"] != id {
		t.Fatalf("sent: %+v", *got)
	}
	if v := (*tokenSends[endpoint])[0].Variables["t"].(string); !strings.HasSuffix(v, "&workspace="+id) {
		t.Fatalf("the token names %s", v)
	}
}

// D3 (the v2.4.0 release candidate): the lookup runs before any workspace is known, so it is sent with the node-level
// token (FW-2), not the project's; the act runs under the id it resolved to.
func TestAWorkspaceNameIsLookedUpUnderTheNodeLevelTokenAndTheActUnderTheResolvedOne(t *testing.T) {
	endpoint, got := fakeRouter(t, lookupLabBook, progressShown)
	if _, stderr, err := runDoorVerb(t, "", "local", "progress", "--workspace", "lab book", "--graphql-endpoint", endpoint); err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	tokens := *tokenSends[endpoint]
	if len(*got) != 2 || !strings.Contains((*got)[0].Query, "workspaceLookup") || (*got)[0].Variables["w"] != "lab book" || len(tokens) != 2 {
		t.Fatalf("sent: %+v", *got)
	}
	if lookup := tokens[0].Variables["t"].(string); strings.Contains(lookup, "workspace=") {
		t.Fatalf("the lookup's token names %s", lookup)
	}
	if act := tokens[1].Variables["t"].(string); !strings.HasSuffix(act, "&workspace=6f9619ff-8b86-4d11-b42d-00c04fc964ff") {
		t.Fatalf("the act's token names %s", act)
	}
}

// D3 (the v2.4.0 release candidate): a name with no project_id declared is resolved with the node-level token, where
// it used to be refused for having no workspace to name in the lookup's token.
func TestAWorkspaceNameWithNoProjectIDIsResolved(t *testing.T) {
	endpoint, got := fakeRouter(t, lookupLabBook, progressShown)
	_, stderr, err := runDoorVerbWith(t, noCheckout, "", "local", "progress", "--workspace", "lab book", "--graphql-endpoint", endpoint)
	if err != nil || len(*got) != 2 {
		t.Fatalf("%v: %s (%d sends)", err, stderr, len(*got))
	}
}

func TestWithNoHostCredentialADoorVerbIsRefusedNamingLocalLogin(t *testing.T) {
	endpoint, got := fakeRouter(t, `{"data":{"listConnections":{"people":[]}}}`)
	_, stderr, err := runDoorVerbWith(t, func(string) { stubIdentityRing(t) }, "", "connection", "list", "--graphql-endpoint", endpoint)
	if !errors.Is(err, errReported) || !strings.Contains(stderr, "run `flmnt login --local`") || len(*got) != 0 || len(*tokenSends[endpoint]) != 0 {
		t.Fatalf("%v: %s (%d sends)", err, stderr, len(*got))
	}
}

func TestARefusedConnectionTokenPassesThroughAndNoOperationIsSent(t *testing.T) {
	endpoint, got := fakeRouter(t, `{"data":{"listConnections":{"people":[]}}}`)
	tokenRefusals[endpoint] = `{"data":null,"errors":[{"message":"CONNECTION_REQUIRED","extensions":{"code":"CONNECTION_REQUIRED","detail":"no connection is known by this credential","remedy":"run flmnt login --local","status":401,"context":"Provenance","details":{}}}]}`
	_, stderr, err := runDoorVerb(t, "", "connection", "list", "--graphql-endpoint", endpoint)
	if !errors.Is(err, errReported) || stderr != "CONNECTION_REQUIRED: no connection is known by this credential\nremedy: run flmnt login --local\n" || len(*got) != 0 {
		t.Fatalf("%v: %q (%d sends)", err, stderr, len(*got))
	}
}

func TestNoLoginsTokenIsEverSentToTheDoor(t *testing.T) {
	token := freshJWT(t, testLocalSub)
	origTok, origCfg := authHeaderLoadToken, authHeaderLoadConfig
	t.Cleanup(func() { authHeaderLoadToken, authHeaderLoadConfig = origTok, origCfg })
	authHeaderLoadToken = func(string) (auth.TokenSet, error) { return auth.TokenSet{AccessToken: token}, nil }
	authHeaderLoadConfig = func() (auth.CLIConfig, error) {
		return auth.CLIConfig{Login: auth.LoginLocal, ServerURL: "http://localhost:8000/mcp", Sub: testLocalSub}, nil
	}
	t.Setenv("FLMNT_TOKEN_URL", "http://localhost:8000/token")
	t.Setenv("FLMNT_CLIENT_ID", cliTool)
	endpoint, got := fakeRouter(t, listTwoPeople, `{"data":{"changeRole":{"status":201}}}`)
	if _, stderr, err := runDoorVerb(t, "", "connection", "role", "i1", "write", "--graphql-endpoint", endpoint); err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	for _, s := range append(append([]doorSent{}, *got...), *tokenSends[endpoint]...) {
		if strings.Contains(s.Auth, token) || strings.Contains(fmt.Sprint(s.Variables), token) {
			t.Fatalf("a login's token was sent: %+v", s)
		}
	}
}
