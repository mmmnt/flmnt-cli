package cmd

import (
	"testing"

	"github.com/mmmnt/flmnt-cli/v2/internal/identity"
)

/*
A missing local identity is the one failure a hook cannot show: brief and derive stay quiet by

	contract. health is where it is surfaced on a loopback server, where the CLI sends no token (CD-10)
	and this machine's flmnt acts as the identity `flmnt login --local` records.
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
