package door

import (
	"os"
	"regexp"
	"sort"
	"testing"

	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

// The contract proof (CL-1, 084f832d): every document the door client sends is validated against
// FLMNT-SPEC-SRV-005's committed SDL, vendored in testdata at a pinned flmnt commit, and the sweep runs both
// ways: a document the SDL does not accept fails, and an operation the SDL exports that no document sends
// fails, unless it is named below with the ruling that keeps it out of this machine's CLI.
var notSentFromHere = map[string]string{
	"openConnection": "CD-3 (1a7c6dbc): a remote guest's setup reaches it through the host's MCP url, after the freeze",
}

// The federation link is the router's business, and its directives are not declared in the SDL itself.
var federationLink = regexp.MustCompile(`(?s)extend schema @link\(.*?\)\s*`)

func loadSDL(t *testing.T) *ast.Schema {
	t.Helper()
	raw, err := os.ReadFile("testdata/subgraph.graphql")
	if err != nil {
		t.Fatal(err)
	}
	sdl := federationLink.ReplaceAllString(string(raw), "")
	schema, gerr := gqlparser.LoadSchema(&ast.Source{Name: "subgraph.graphql", Input: sdl})
	if gerr != nil {
		t.Fatalf("the vendored SDL does not load: %v", gerr)
	}
	return schema
}

func TestEveryDocumentTheCLISendsIsValidAgainstTheDoorsSDL(t *testing.T) {
	schema := loadSDL(t)
	if len(DocumentNames()) == 0 {
		t.Fatal("no documents registered: the sweep would pass with nothing checked")
	}
	for _, name := range DocumentNames() {
		if _, err := gqlparser.LoadQuery(schema, documents[name]); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestEveryOperationTheSDLExportsIsSentOrNamedAsNotSentFromHere(t *testing.T) {
	schema := loadSDL(t)
	sent := map[string]bool{}
	for _, name := range DocumentNames() {
		doc, err := gqlparser.LoadQuery(schema, documents[name])
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, op := range doc.Operations {
			for _, sel := range op.SelectionSet {
				if f, ok := sel.(*ast.Field); ok {
					sent[f.Name] = true
				}
			}
		}
	}
	var exported []string
	for _, root := range []*ast.Definition{schema.Query, schema.Mutation} {
		if root == nil {
			continue
		}
		for _, f := range root.Fields {
			if len(f.Name) > 1 && f.Name[:2] == "__" {
				continue
			}
			exported = append(exported, f.Name)
		}
	}
	sort.Strings(exported)
	if len(exported) == 0 {
		t.Fatal("the SDL exports no operation: the sweep would pass with nothing checked")
	}
	for _, op := range exported {
		_, excluded := notSentFromHere[op]
		switch {
		case sent[op] && excluded:
			t.Errorf("%s is sent, but named as not sent from here (%s)", op, notSentFromHere[op])
		case !sent[op] && !excluded:
			t.Errorf("the door exports %s and no verb sends it", op)
		}
	}
	for op := range notSentFromHere {
		found := false
		for _, e := range exported {
			found = found || e == op
		}
		if !found {
			t.Errorf("%s is named as not sent from here, but the SDL no longer exports it", op)
		}
	}
}
