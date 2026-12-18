package cmd

import (
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// doorVerbs is every door verb in the command tree: each leaf that doorCommand marked (it takes --graphql-endpoint).
func doorVerbs(c *cobra.Command, path []string, out *[][]string) {
	for _, sub := range c.Commands() {
		p := append(append([]string{}, path...), sub.Name())
		if sub.HasSubCommands() {
			doorVerbs(sub, p, out)
		} else if sub.Flags().Lookup("graphql-endpoint") != nil {
			*out = append(*out, p)
		}
	}
}

var (
	flagNamed    = regexp.MustCompile("(?:^|[\\s(`])--([a-z][a-z-]*)")
	commandNamed = regexp.MustCompile("`flmnt ([^`]*)`")
)

// unknownFlags is every flag text names that does not exist: one inside a `flmnt <command> ...` span is that
// command's, checked on it; any other is verb's own.
func unknownFlags(verb *cobra.Command, text string) []string {
	has := func(c *cobra.Command, name string) bool {
		return c.Flags().Lookup(name) != nil || c.InheritedFlags().Lookup(name) != nil
	}
	var bad []string
	for _, m := range commandNamed.FindAllStringSubmatch(text, -1) {
		named, _, err := rootCmd.Find(strings.Fields(m[1]))
		if err != nil || named == rootCmd {
			bad = append(bad, "`flmnt "+m[1]+"`")
			continue
		}
		for _, f := range flagNamed.FindAllStringSubmatch(m[1], -1) {
			if !has(named, f[1]) {
				bad = append(bad, "--"+f[1]+" of `"+named.CommandPath()+"`")
			}
		}
	}
	for _, f := range flagNamed.FindAllStringSubmatch(commandNamed.ReplaceAllString(text, ""), -1) {
		if !has(verb, f[1]) {
			bad = append(bad, "--"+f[1])
		}
	}
	return bad
}

/*
D3 (the v2.4.0 release candidate, L21's run): outside a checkout `connection list` refused with "pass --workspace <id>",
a flag list did not have. Every verb in the tree that takes --graphql-endpoint is run outside a checkout, with no
argument, one and two, and every flag its refusals name must exist: on the verb itself, or, inside a
`flmnt <command>` the refusal names, on that command.
*/
func TestEveryDoorVerbsRefusalNamesOnlyFlagsTheVerbHas(t *testing.T) {
	var verbs [][]string
	doorVerbs(rootCmd, nil, &verbs)
	if len(verbs) < 6 {
		t.Fatalf("the sweep found %d door verbs: %v", len(verbs), verbs)
	}
	for _, verb := range verbs {
		for _, args := range [][]string{nil, {"a"}, {"a", "read"}} {
			endpoint, _ := fakeRouter(t, notFound)
			argv := append(append(append([]string{}, verb...), args...), "--graphql-endpoint", endpoint)
			_, stderr, err := runDoorVerbWith(t, noCheckout, "", argv...)
			said := stderr
			if err != nil {
				said += "\n" + err.Error()
			}
			c, _, _ := rootCmd.Find(verb)
			if bad := unknownFlags(c, said); len(bad) > 0 {
				t.Errorf("`flmnt %s %s` names %v, which do not exist:\n%s", strings.Join(verb, " "), strings.Join(args, " "), bad, said)
			}
		}
	}
}

// D3: connection list takes --workspace, a name or an id, resolved through the door's lookup like every other verb's.
func TestConnectionListResolvesAWorkspaceNameOutsideACheckout(t *testing.T) {
	endpoint, got := fakeRouter(t, lookupLabBook, `{"data":{"listConnections":{"people":[]}}}`)
	_, stderr, err := runDoorVerbWith(t, noCheckout, "", "connection", "list", "--workspace", "lab book", "--graphql-endpoint", endpoint)
	if err != nil || len(*got) != 2 || !strings.Contains((*got)[0].Query, "workspaceLookup") {
		t.Fatalf("%v: %s %+v", err, stderr, *got)
	}
	if act := (*tokenSends[endpoint])[1].Variables["t"].(string); !strings.HasSuffix(act, "&workspace=6f9619ff-8b86-4d11-b42d-00c04fc964ff") {
		t.Fatal("the list's token does not name the resolved workspace")
	}
}

// allCommands is every command in the tree, root first.
func allCommands(c *cobra.Command) []*cobra.Command {
	out := []*cobra.Command{c}
	for _, sub := range c.Commands() {
		out = append(out, allCommands(sub)...)
	}
	return out
}

// The same rule for the router client every read and write command builds: with no endpoint to reach, the refusal
// names --graphql-endpoint only to a command that has it (brief, gate, derive, record and the session hooks do not).
func TestEveryCommandsNoEndpointRefusalNamesOnlyFlagsItHas(t *testing.T) {
	t.Setenv("FILAMENT_GRAPHQL_ENDPOINT", "")
	t.Setenv("FLMNT_GRAPHQL_ENDPOINT", "")
	resetFlags(rootCmd)
	for _, c := range allCommands(rootCmd) {
		_, err := graphQLClientFor(c, "")
		if err == nil {
			t.Fatalf("`%s` built a client with no endpoint", c.CommandPath())
		}
		if bad := unknownFlags(c, err.Error()); len(bad) > 0 {
			t.Errorf("`%s` names %v, which do not exist: %v", c.CommandPath(), bad, err)
		}
	}
}
