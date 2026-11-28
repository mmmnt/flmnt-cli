package door

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/mmmnt/flmnt-cli/v2/internal/apiclient"
)

type seen struct {
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables"`
	Auth      string         `json:"-"`
}

// fakeDoor answers each request with the next body; it records what it was sent.
func fakeDoor(t *testing.T, bodies ...string) (*Client, *[]seen) {
	t.Helper()
	var mu sync.Mutex
	var got []seen
	i := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var s seen
		_ = json.NewDecoder(r.Body).Decode(&s)
		s.Auth = r.Header.Get("Authorization")
		mu.Lock()
		got = append(got, s)
		body := bodies[min(i, len(bodies)-1)]
		i++
		mu.Unlock()
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	c, err := New(srv.URL+"/graphql", "")
	if err != nil {
		t.Fatal(err)
	}
	return c, &got
}

func TestNewRefusesAnEndpointOffThisMachine(t *testing.T) {
	for _, endpoint := range []string{"https://flmnt.example/graphql", "http://10.0.0.4:4000/graphql", "not a url"} {
		_, err := New(endpoint, "")
		if !errors.Is(err, ErrNotLoopback) {
			t.Fatalf("%s: expected ErrNotLoopback, got %v", endpoint, err)
		}
	}
	for _, endpoint := range []string{"http://127.0.0.1:4000/graphql", "http://localhost:4000/graphql", "http://[::1]:4000/graphql"} {
		if _, err := New(endpoint, ""); err != nil {
			t.Fatalf("%s: %v", endpoint, err)
		}
	}
}

/*
The router the door sits behind requires the harness token on this machine (QRM-ADR-015), and the

	founder ruled the CLI sends it again on loopback (2026-11-28, flmnt 78e9695d). A client built with
	a token sends it as the bearer; one built without sends no Authorization header at all.
*/
func TestTheDoorSendsTheHarnessTokenItIsGiven(t *testing.T) {
	var auth []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = append(auth, r.Header.Get("Authorization"))
		_, _ = io.WriteString(w, `{"data":{"listConnections":{"people":[]}}}`)
	}))
	t.Cleanup(srv.Close)
	for _, token := range []string{"harness-token", ""} {
		c, err := New(srv.URL+"/graphql", token)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.ListConnections(); err != nil {
			t.Fatal(err)
		}
	}
	if len(auth) != 2 || auth[0] != "Bearer harness-token" || auth[1] != "" {
		t.Fatalf("Authorization sent: %q, want the bearer, then none", auth)
	}
}

func TestLookupWorkspaceAnswersTheLiveWorkspace(t *testing.T) {
	c, got := fakeDoor(t, `{"data":{"workspaceLookup":{"id":"6f9619ff-8b86-4d11-b42d-00c04fc964ff","name":"lab book","by":"local_a","at":"2026-11-26T00:00:00Z"}}}`)
	ws, err := c.LookupWorkspace("lab book")
	if err != nil {
		t.Fatal(err)
	}
	if ws.ID != "6f9619ff-8b86-4d11-b42d-00c04fc964ff" || ws.Name != "lab book" {
		t.Fatalf("answer: %+v", ws)
	}
	if (*got)[0].Variables["w"] != "lab book" {
		t.Fatalf("variables: %+v", (*got)[0].Variables)
	}
}

func TestLookupWorkspacePassesTheRefusalThrough(t *testing.T) {
	c, _ := fakeDoor(t, `{"data":null,"errors":[{"message":"WORKSPACE_NOT_FOUND","extensions":{"code":"WORKSPACE_NOT_FOUND","detail":"no live workspace lab book","remedy":"name a live workspace","status":404,"context":"Workspaces","details":{"workspace":"lab book"}}}]}`)
	_, err := c.LookupWorkspace("lab book")
	var refusal *apiclient.Refusal
	if !errors.As(err, &refusal) || refusal.Code != "WORKSPACE_NOT_FOUND" {
		t.Fatalf("expected the refusal, got %v", err)
	}
}

func TestCreateInviteSendsOneKeyAndAnswersTheCodeOnce(t *testing.T) {
	c, got := fakeDoor(t, `{"data":{"createInvite":{"status":201,"inviteId":"47526757-130f-4f52-981c-e1ff0e4ae394","code":"QQBK4-9HFXD-Q9AA7-FWCSV"}}}`)
	inv, err := c.CreateInvite("6f9619ff-8b86-4d11-b42d-00c04fc964ff", "write")
	if err != nil {
		t.Fatal(err)
	}
	if inv.Status != 201 || inv.Code == nil || *inv.Code != "QQBK4-9HFXD-Q9AA7-FWCSV" {
		t.Fatalf("answer: %+v", inv)
	}
	vars := (*got)[0].Variables
	key, _ := vars["k"].(string)
	if len(key) != 36 || key[14] != '4' || vars["r"] != "write" || vars["w"] != "6f9619ff-8b86-4d11-b42d-00c04fc964ff" {
		t.Fatalf("variables: %+v", vars)
	}
}

func TestCreateInviteWithNoRoleSendsNone(t *testing.T) {
	c, got := fakeDoor(t, `{"data":{"createInvite":{"status":201,"inviteId":"i","code":"C"}}}`)
	if _, err := c.CreateInvite("w", ""); err != nil {
		t.Fatal(err)
	}
	if _, sent := (*got)[0].Variables["r"]; sent {
		t.Fatalf("a role was sent: %+v", (*got)[0].Variables)
	}
}

func TestCreateInviteRetriesAnUnknownOutcomeWithTheSameKey(t *testing.T) {
	var mu sync.Mutex
	var keys []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var s seen
		_ = json.NewDecoder(r.Body).Decode(&s)
		mu.Lock()
		keys = append(keys, s.Variables["k"].(string))
		first := len(keys) == 1
		mu.Unlock()
		if first {
			// The send landed, and the answer is lost: the connection drops before a byte is written.
			conn, _, _ := w.(http.Hijacker).Hijack()
			_ = conn.Close()
			return
		}
		_, _ = io.WriteString(w, `{"data":{"createInvite":{"status":200,"inviteId":"47526757-130f-4f52-981c-e1ff0e4ae394","code":null}}}`)
	}))
	defer srv.Close()
	c, _ := New(srv.URL, "")

	inv, err := c.CreateInvite("w", "read")
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 || keys[0] != keys[1] {
		t.Fatalf("the retry must reuse the invocation's key: %v", keys)
	}
	if inv.Status != 200 || inv.Code != nil {
		t.Fatalf("a repeat answers 200 and no code: %+v", inv)
	}
}

func TestEachInvocationMintsItsOwnKey(t *testing.T) {
	c, got := fakeDoor(t, `{"data":{"createInvite":{"status":201,"inviteId":"i","code":"C"}}}`)
	_, _ = c.CreateInvite("w", "")
	_, _ = c.CreateInvite("w", "")
	if (*got)[0].Variables["k"] == (*got)[1].Variables["k"] {
		t.Fatalf("two invocations shared a key")
	}
}

func TestCreateInviteDoesNotRetryARefusal(t *testing.T) {
	c, got := fakeDoor(t, `{"data":null,"errors":[{"message":"IDEMPOTENCY_KEY_REUSED","extensions":{"code":"IDEMPOTENCY_KEY_REUSED","detail":"d","remedy":"r","status":409,"context":"Memory","details":{}}}]}`)
	if _, err := c.CreateInvite("w", ""); err == nil {
		t.Fatal("expected the refusal")
	}
	if len(*got) != 1 {
		t.Fatalf("a refusal was retried: %d sends", len(*got))
	}
}

func TestListConnectionsGroupsByPerson(t *testing.T) {
	c, _ := fakeDoor(t, `{"data":{"listConnections":{"people":[{"sub":"local_s","inviteId":"i1","workspace":"w","role":"write","tools":[{"clientId":"local_c","connectionId":"c1","openedAt":"t"}]},{"sub":null,"inviteId":"i2","workspace":"w","role":"read","tools":[]}]}}}`)
	list, err := c.ListConnections()
	if err != nil {
		t.Fatal(err)
	}
	if len(list.People) != 2 || *list.People[0].Sub != "local_s" || list.People[1].Sub != nil || list.People[0].Tools[0].ConnectionID != "c1" {
		t.Fatalf("answer: %+v", list)
	}
}

func TestAcknowledgementsCarryTheirStatus(t *testing.T) {
	c, got := fakeDoor(t,
		`{"data":{"changeRole":{"status":201}}}`,
		`{"data":{"deleteInvite":{"status":200}}}`,
		`{"data":{"deleteConnection":{"status":201}}}`)
	role, err := c.ChangeRole("local_s", "read", "")
	if err != nil || role.Status != 201 {
		t.Fatalf("changeRole: %+v %v", role, err)
	}
	inv, err := c.DeleteInvite("local_s", "w2")
	if err != nil || inv.Status != 200 {
		t.Fatalf("deleteInvite: %+v %v", inv, err)
	}
	conn, err := c.DeleteConnection("local_s", "local_c", "")
	if err != nil || conn.Status != 201 {
		t.Fatalf("deleteConnection: %+v %v", conn, err)
	}
	if _, sent := (*got)[0].Variables["w"]; sent {
		t.Fatalf("no workspace named, none sent: %+v", (*got)[0].Variables)
	}
	if (*got)[1].Variables["w"] != "w2" || (*got)[2].Variables["c"] != "local_c" {
		t.Fatalf("variables: %+v %+v", (*got)[1].Variables, (*got)[2].Variables)
	}
}

func TestParityAnswersTheResultOrTheAbsence(t *testing.T) {
	c, _ := fakeDoor(t,
		`{"data":{"parityResult":{"__typename":"ParityResult","workspace":"w","parity":{"ok":false,"differences":["graph: 2 missing"]},"at":"t"}}}`,
		`{"data":{"parityResult":{"__typename":"Absence","status":"not_found","detail":"no finished rebuild"}}}`)
	got, absent, err := c.ParityOf("w")
	if err != nil || absent != nil || got.Parity.OK || got.Parity.Differences[0] != "graph: 2 missing" {
		t.Fatalf("result: %+v %+v %v", got, absent, err)
	}
	got, absent, err = c.ParityOf("w")
	if err != nil || got != nil || absent.Detail != "no finished rebuild" || absent.Status != "not_found" {
		t.Fatalf("absence: %+v %+v %v", got, absent, err)
	}
}

func TestProgressAnswersTheResultOrTheAbsence(t *testing.T) {
	c, _ := fakeDoor(t,
		`{"data":{"rebuildProgress":{"__typename":"RebuildProgress","workspace":"w","replayed":42,"at":"t"}}}`,
		`{"data":{"rebuildProgress":{"__typename":"Absence","status":"not_found","detail":"none"}}}`)
	got, _, err := c.ProgressOf("w")
	if err != nil || got.Replayed != 42 {
		t.Fatalf("result: %+v %v", got, err)
	}
	_, absent, err := c.ProgressOf("w")
	if err != nil || absent == nil {
		t.Fatalf("absence: %+v %v", absent, err)
	}
}

func TestAnUnknownUnionMemberIsAnError(t *testing.T) {
	c, _ := fakeDoor(t, `{"data":{"parityResult":{"__typename":"Surprise"}}}`)
	if _, _, err := c.ParityOf("w"); err == nil || !strings.Contains(err.Error(), "Surprise") {
		t.Fatalf("expected an error naming the member, got %v", err)
	}
}
