package testhome

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMain(m *testing.M) { Main(m) }

// moduleRoot is the folder holding go.mod, found from this package's own folder upward.
func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod above this package")
		}
		dir = parent
	}
}

// callsTesthome says whether fn's body calls testhome.Run or testhome.Main (or, inside this package, Run or Main).
func callsTesthome(fn *ast.FuncDecl, inPackage bool) bool {
	found := false
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		switch f := call.Fun.(type) {
		case *ast.SelectorExpr:
			if x, ok := f.X.(*ast.Ident); ok && x.Name == "testhome" && (f.Sel.Name == "Run" || f.Sel.Name == "Main") {
				found = true
			}
		case *ast.Ident:
			if inPackage && (f.Name == "Run" || f.Name == "Main") {
				found = true
			}
		}
		return !found
	})
	return found
}

/*
v2.4.1: a test once wrote into this machine's real ~/.flmnt, because its package's isolation was set up by hand and
that package had none. Every folder of the module that holds Go tests (found by walking the module, never listed)
must have a TestMain that runs them through testhome, which points HOME at a temporary directory.
*/
func TestEveryPackageWithTestsRunsThemInATemporaryHome(t *testing.T) {
	root := moduleRoot(t)
	var checked int
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		name := d.Name()
		if path != root && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "testdata" || name == "vendor") {
			return filepath.SkipDir
		}
		if path != root {
			if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil {
				return filepath.SkipDir
			}
		}
		tests, _ := filepath.Glob(filepath.Join(path, "*_test.go"))
		if len(tests) == 0 {
			return nil
		}
		checked++
		guarded := false
		for _, file := range tests {
			f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
			if err != nil {
				return err
			}
			for _, decl := range f.Decls {
				if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.Name == "TestMain" && callsTesthome(fn, f.Name.Name == "testhome") {
					guarded = true
				}
			}
		}
		if !guarded {
			rel, _ := filepath.Rel(root, path)
			t.Errorf("%s has tests and no TestMain running them through testhome.Run or testhome.Main", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 10 {
		t.Fatalf("the sweep checked %d packages: it is not walking the module", checked)
	}
}
