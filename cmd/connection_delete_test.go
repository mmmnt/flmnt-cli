package cmd

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func atTerminal(t *testing.T, yes bool) {
	t.Helper()
	orig := stdinIsTerminal
	stdinIsTerminal = func(*cobra.Command) bool { return yes }
	t.Cleanup(func() { stdinIsTerminal = orig })
}

func TestDeleteWithoutATerminalOrYesIsRefusedAndSendsNoDelete(t *testing.T) {
	atTerminal(t, false)
	endpoint, got := fakeRouter(t, `{"data":{"deleteInvite":{"status":201}}}`)
	_, stderr, err := runDoorVerb(t, "", "connection", "delete", "local_s", "--graphql-endpoint", endpoint)
	if !errors.Is(err, errReported) || !strings.Contains(stderr, "pass --yes") {
		t.Fatalf("%v: %s", err, stderr)
	}
	if len(*got) != 0 {
		t.Fatalf("a delete was sent: %+v", *got)
	}
}

func TestDeleteAsksAtATerminalAndANoDeletesNothing(t *testing.T) {
	atTerminal(t, true)
	endpoint, got := fakeRouter(t, `{"data":{"deleteInvite":{"status":201}}}`)
	out, _, err := runDoorVerb(t, "n\n", "connection", "delete", "local_s", "--graphql-endpoint", endpoint)
	if err != nil || !strings.Contains(out, "End local_s: their invite, its code and every connection under it? [y/N]") || !strings.Contains(out, "Nothing deleted.") {
		t.Fatalf("%v: %q", err, out)
	}
	if len(*got) != 0 {
		t.Fatalf("a delete was sent: %+v", *got)
	}
}

func TestDeleteAYesAtATerminalEndsThePerson(t *testing.T) {
	atTerminal(t, true)
	endpoint, got := fakeRouter(t, `{"data":{"deleteInvite":{"status":201}}}`)
	out, _, err := runDoorVerb(t, "y\n", "connection", "delete", "local_s", "--graphql-endpoint", endpoint)
	if err != nil || !strings.Contains(out, "Ended local_s: their invite") {
		t.Fatalf("%v: %q", err, out)
	}
	if len(*got) != 1 || !strings.Contains((*got)[0].Query, "deleteInvite") {
		t.Fatalf("sent: %+v", *got)
	}
}

func TestDeleteWithYesAndClientEndsOneTool(t *testing.T) {
	atTerminal(t, false)
	endpoint, got := fakeRouter(t, `{"data":{"deleteConnection":{"status":200}}}`)
	out, _, err := runDoorVerb(t, "", "connection", "delete", "local_s", "--client", "local_c", "--yes", "--graphql-endpoint", endpoint)
	if err != nil || !strings.Contains(out, "Nothing to do: the connection of local_c for local_s was already ended.") {
		t.Fatalf("%v: %q", err, out)
	}
	v := (*got)[0].Variables
	if !strings.Contains((*got)[0].Query, "deleteConnection") || v["s"] != "local_s" || v["c"] != "local_c" {
		t.Fatalf("sent: %+v", *got)
	}
}

func TestDeleteByConnectionIDEndsThatTool(t *testing.T) {
	atTerminal(t, false)
	endpoint, got := fakeRouter(t, listTwoPeople, `{"data":{"deleteConnection":{"status":201}}}`)
	if _, stderr, err := runDoorVerb(t, "", "connection", "delete", "c1", "--yes", "--graphql-endpoint", endpoint); err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	v := (*got)[1].Variables
	if v["s"] != "local_5f1c9b2e-3d4a-4b6c-8e7f-9a0b1c2d3e4f" || v["c"] != "local_7a8b9c0d-1e2f-4a3b-8c4d-5e6f7a8b9c0d" || v["w"] != "6f9619ff-8b86-4d11-b42d-00c04fc964ff" {
		t.Fatalf("variables: %+v", v)
	}
}

/*
Found by the end-to-end pass: a container's stdin is /dev/null, a character device, which the first check

	took for a terminal, so delete asked a question nobody could answer instead of refusing. /dev/null is not
	a terminal.
*/
func TestDevNullIsNotATerminal(t *testing.T) {
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	c := &cobra.Command{}
	c.SetIn(f)
	if stdinIsTerminal(c) {
		t.Fatal("/dev/null was taken for a terminal")
	}
}
