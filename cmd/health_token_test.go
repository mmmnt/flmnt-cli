package cmd

import (
	"strings"
	"testing"

	"github.com/mmmnt/flmnt-cli/v2/internal/auth"
	"github.com/mmmnt/flmnt-cli/v2/internal/identity"
)

/*
A missing local identity is the one failure a hook cannot show: brief and derive stay quiet by

	contract. health is where it is surfaced on a loopback server: the sub `flmnt login --local`
	records, which the harness token is approved for.
*/
func TestHealthReportsTheLocalIdentityOnALoopbackServer(t *testing.T) {
	stubLocalIdentity(t, identity.Identity{Sub: testLocalSub}, nil)
	r := localIdentityResult()
	if !r.OK || r.Service != "identity" || r.Message != testLocalSub {
		t.Fatalf("got %+v", r)
	}
}

func TestHealthNamesTheLocalLoginWhenThereIsNoIdentity(t *testing.T) {
	stubLocalIdentity(t, identity.Identity{}, identity.ErrNotFound)
	r := localIdentityResult()
	if r.OK || r.Message != "no local identity: run `flmnt login --local`" {
		t.Fatalf("got %+v", r)
	}
}

/*
With the harness token back (flmnt 78e9695d), a missing or stale token is the other failure a hook

	cannot show. On a loopback server health reports the token `flmnt login --local` stored, with who
	it is for, or that there is none and the login that stores one.
*/
func TestHealthReportsTheStoredLocalTokenOnALoopbackServer(t *testing.T) {
	stubKeychain(t, idToken(t, `{"sub":"local_a478d4c8","email":"mike@flmnt.ai","exp":4102444800}`), nil)

	r := localTokenResult(healthCmd, "http://localhost:8000/mcp")
	if !r.OK || r.Service != "token" || !strings.Contains(r.Message, "mike@flmnt.ai") {
		t.Fatalf("got %+v, want ok with who the token is for", r)
	}
}

func TestHealthNamesTheLocalLoginWhenNoTokenIsStored(t *testing.T) {
	stubKeychain(t, "", auth.ErrNotFound)

	r := localTokenResult(healthCmd, "http://localhost:8000/mcp")
	want := "not logged in to http://localhost:8000/mcp: run `flmnt login --local --server-url http://localhost:8000/mcp`"
	if r.OK || r.Message != want {
		t.Fatalf("got %+v, want down with %q", r, want)
	}
}
