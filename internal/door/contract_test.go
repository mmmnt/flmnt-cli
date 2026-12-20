package door

import (
	"os"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

// The contract proof (CL-1, 084f832d): every document the door client sends is validated against
// FLMNT-SPEC-SRV-005's committed SDL, vendored in testdata from the pinned flmnt release, and the sweep runs both
// ways: a document the SDL does not accept fails, and an operation the SDL exports that no document sends
// fails, unless it is named below with the ruling that keeps it out of this machine's CLI.
var notSentFromHere = map[string]string{
	"openConnection":    "CD-3 (1a7c6dbc): a remote guest's setup reaches it through the host's MCP url, after the freeze",
	"tunnelState":       "TQ-1 (de1c73b8): FLMNT-SPEC-SRV-012's guard reads it; `connection tunnel on|off` issues only the commands (TN-3, 44fe5834)",
	"healthStatus":      "FLMNT-SPEC-HLT-001: read by the node's health probe; EXT-05 names no CLI verb over it",
	"perToolProvenance": "FLMNT-SPEC-PRV-008, an MCP tool's read; EXT-05 names no CLI verb over it",

	"startRebuild": "rank 205 (#549): `local rebuild` sends it once that rank is built",
	"startExport":  waitsOnExportsFolder,
	"startImport":  waitsOnExportsFolder,
	"exportResult": waitsOnExportsFolder,
	"importResult": waitsOnExportsFolder,

	"correctMistake":            memoryTool,
	"createConversationStream":  memoryTool,
	"createDomainStream":        memoryTool,
	"createKeyframeStream":      memoryTool,
	"createMetricsStream":       memoryTool,
	"createMistakeStream":       memoryTool,
	"createOperationalStream":   memoryTool,
	"createPlanStream":          memoryTool,
	"createProbesStream":        memoryTool,
	"getStreamMetadata":         memoryTool,
	"graphNeighbourhood":        memoryTool,
	"listStreams":               memoryTool,
	"peekStream":                memoryTool,
	"readKeyframe":              memoryTool,
	"readPlan":                  memoryTool,
	"recordAttestation":         memoryTool,
	"recordDecision":            memoryTool,
	"recordExploration":         memoryTool,
	"recordMetric":              memoryTool,
	"recordMistake":             memoryTool,
	"recordOperationalDecision": memoryTool,
	"recordPlan":                memoryTool,
	"recordSplit":               memoryTool,
	"recordSupersession":        memoryTool,
	"searchEvents":              memoryTool,
	"sliceEvents":               memoryTool,
	"writeKeyframe":             memoryTool,
}

// waitsOnExportsFolder is why the export's and the import's doors are not sent: rank 206 (#550), `export` and `import`,
// prints the archive's host path from the running core's bind of the node's exports folder, which a released node gains
// with FLMNT-SCAF-38 (rank 203), not yet built in flmnt.
const waitsOnExportsFolder = "rank 206 (#550): `export` and `import` wait on FLMNT-SCAF-38 (rank 203), the released node's exports folder"

// memoryTool is why a memory operation is not sent from here.
const memoryTool = "a memory tool's (FLMNT-SPEC-SRV-001): the MCP issues it for its clients through the router; EXT-05 names no CLI verb over it"

// The federation link is the router's business, and its directives are not declared in the SDL itself.
var federationLink = regexp.MustCompile(`(?s)extend schema @link\(.*?\)\s*`)

// federationImports declares the one imported directive the SDL uses on its fields, as the link's import
// gives it (federation v2.5's Scope taken as a String): stripping the link would otherwise leave it undefined.
const federationImports = "\ndirective @requiresScopes(scopes: [[String!]!]!) on FIELD_DEFINITION | OBJECT | INTERFACE | SCALAR | ENUM\n"

func loadSDL(t *testing.T) *ast.Schema {
	t.Helper()
	raw, err := os.ReadFile("testdata/subgraph.graphql")
	if err != nil {
		t.Fatal(err)
	}
	sdl := federationLink.ReplaceAllString(string(raw), "") + federationImports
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
	for _, root := range []*ast.Definition{schema.Query, schema.Mutation, schema.Subscription} {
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

// The Go answer types are held to the SDL's field types too: a hand-written fixture agreeing with a wrong Go type
// proves nothing (an Absence's status was once an int, where the SDL says String and the door answers
// "not_found"). Each Go type is paired with the SDL type it decodes; every json field must exist there with a
// matching scalar.
func TestEveryAnswerTypeDecodesTheSDLsFieldTypes(t *testing.T) {
	schema := loadSDL(t)
	pairs := map[string]any{
		"WorkspaceLookup": Workspace{},
		"InviteAnswer":    Invite{},
		"Person":          Person{},
		"Tool":            Tool{},
		"ConnectionsList": Connections{},
		"Acknowledgement": Ack{},
		"Absence":         Absence{},
		"Parity":          Parity{},
		"ParityResult":    ParityResult{},
		"RebuildProgress": RebuildProgress{},
		"RebuildOutcome":  RebuildOutcome{},
		"DeletionOutcome": DeletionOutcome{},
	}
	for sdlName, value := range pairs {
		def := schema.Types[sdlName]
		if def == nil {
			t.Errorf("the SDL has no type %s", sdlName)
			continue
		}
		rt := reflect.TypeOf(value)
		for i := 0; i < rt.NumField(); i++ {
			f := rt.Field(i)
			name := strings.Split(f.Tag.Get("json"), ",")[0]
			field := def.Fields.ForName(name)
			if field == nil {
				t.Errorf("%s.%s: the SDL's %s has no field %q", rt.Name(), f.Name, sdlName, name)
				continue
			}
			if msg := matches(field.Type, f.Type); msg != "" {
				t.Errorf("%s.%s (%s): %s", rt.Name(), f.Name, field.Type.String(), msg)
			}
		}
	}
}

func matches(sdl *ast.Type, go_ reflect.Type) string {
	if go_.Kind() == reflect.Pointer {
		if sdl.NonNull {
			return "a pointer for a non-null field"
		}
		go_ = go_.Elem()
	}
	if sdl.Elem != nil {
		if go_.Kind() != reflect.Slice {
			return "a list in the SDL, " + go_.Kind().String() + " in Go"
		}
		return matches(sdl.Elem, go_.Elem())
	}
	want := map[string]reflect.Kind{"String": reflect.String, "ID": reflect.String, "Int": reflect.Int, "Boolean": reflect.Bool}
	if k, scalar := want[sdl.NamedType]; scalar {
		if go_.Kind() != k {
			return "the SDL's " + sdl.NamedType + " is " + go_.Kind().String() + " in Go"
		}
		return ""
	}
	if go_.Kind() != reflect.Struct {
		return "an object in the SDL, " + go_.Kind().String() + " in Go"
	}
	return ""
}
