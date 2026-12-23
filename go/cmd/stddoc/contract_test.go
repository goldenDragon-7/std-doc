package main

// contract_test.go — the CLI half of the self-testing harness. Pins the exact
// subcommand surface and the port floor by RUNNING the real dispatch, so a
// dropped verb, a re-introduced phantom verb, or a moved port floor fails
// `go test` automatically.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"stddoc/internal/serve"
)

// CAPABILITY: the documented subcommand surface is exactly the real one.
//   - every documented verb dispatches (does NOT report "unknown command")
//   - every retired/phantom verb is gone (DOES report "unknown command")
func TestContract_SubcommandSurface(t *testing.T) {
	// Keep CLI dispatch hermetic (no probing of user ~/.config/stddoc or port band).
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			_, _ = w.Write([]byte(`{"status":"ok","mounts":0}`))
		case "/api/v1/mounts":
			_, _ = w.Write([]byte(`{"ok":true,"mounts":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	t.Setenv("STDDOC_CONFIG_DIR", t.TempDir())
	t.Setenv("STDDOC_HOST_URL", ts.URL)

	documented := []string{
		"help", "version", "publish", "lint", "freeze", "serve",
		"daemon", "unmount", "inject", "ls", "status",
		"roll", "graduate", "primitives", "templates", "bundle-codraw",
	}
	for _, v := range documented {
		_, err := captureStdout(t, func() error { return run([]string{v}) })
		if err != nil && strings.Contains(err.Error(), "unknown command") {
			t.Errorf("documented verb %q must dispatch, got unknown-command error", v)
		}
	}
	// the 6 retired lifecycle verbs (Python→Go port dropped them on purpose) —
	// they must STAY gone; a re-added phantom verb is a regression to flag.
	phantom := []string{"shelve", "wake", "lock", "seal", "register", "validate"}
	for _, v := range phantom {
		err := run([]string{v})
		if err == nil || !strings.Contains(err.Error(), "unknown command") {
			t.Errorf("retired verb %q must report 'unknown command', got: %v", v, err)
		}
	}
}

// CAPABILITY: every non-alias case in main.go's `switch cmd` inside run() is
// registered in TestContract_SubcommandSurface's documented list (and vice versa),
// so contract_test.go can never drift stale when a new subcommand is added.
func TestContract_MainSwitchParity(t *testing.T) {
	fset := token.NewFileSet()
	mainAST, err := parser.ParseFile(fset, "main.go", nil, 0)
	if err != nil {
		t.Fatalf("parse main.go: %v", err)
	}
	contractAST, err := parser.ParseFile(fset, "contract_test.go", nil, 0)
	if err != nil {
		t.Fatalf("parse contract_test.go: %v", err)
	}

	mainVerbs := extractRunSwitchVerbs(t, mainAST)
	docVerbs := extractDocumentedSlice(t, contractAST)

	docSet := make(map[string]bool, len(docVerbs))
	for _, v := range docVerbs {
		docSet[v] = true
	}
	mainSet := make(map[string]bool, len(mainVerbs))
	for _, v := range mainVerbs {
		mainSet[v] = true
	}

	for _, v := range mainVerbs {
		if !docSet[v] {
			t.Errorf("main.go subcommand %q is missing from contract_test.go documented slice", v)
		}
	}
	for _, v := range docVerbs {
		if !mainSet[v] {
			t.Errorf("contract_test.go documented subcommand %q is missing from main.go run() switch", v)
		}
	}
}

func extractRunSwitchVerbs(t *testing.T, f *ast.File) []string {
	t.Helper()
	var verbs []string
	seen := map[string]bool{}
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "run" || fn.Body == nil {
			continue
		}
		for _, stmt := range fn.Body.List {
			sw, ok := stmt.(*ast.SwitchStmt)
			if !ok {
				continue
			}
			for _, c := range sw.Body.List {
				cc, ok := c.(*ast.CaseClause)
				if !ok || len(cc.List) == 0 {
					continue
				}
				for _, expr := range cc.List {
					lit, ok := expr.(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						continue
					}
					val, err := strconv.Unquote(lit.Value)
					if err != nil || strings.HasPrefix(val, "-") {
						continue
					}
					if !seen[val] {
						seen[val] = true
						verbs = append(verbs, val)
					}
				}
			}
		}
	}
	if len(verbs) == 0 {
		t.Fatal("failed to extract any subcommand cases from main.go run()")
	}
	return verbs
}

func extractDocumentedSlice(t *testing.T, f *ast.File) []string {
	t.Helper()
	var verbs []string
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "TestContract_SubcommandSurface" || fn.Body == nil {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			assign, ok := n.(*ast.AssignStmt)
			if !ok || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
				return true
			}
			ident, ok := assign.Lhs[0].(*ast.Ident)
			if !ok || ident.Name != "documented" {
				return true
			}
			comp, ok := assign.Rhs[0].(*ast.CompositeLit)
			if !ok {
				return true
			}
			for _, elt := range comp.Elts {
				lit, ok := elt.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					continue
				}
				if val, err := strconv.Unquote(lit.Value); err == nil {
					verbs = append(verbs, val)
				}
			}
			return false
		})
	}
	if len(verbs) == 0 {
		t.Fatal("failed to extract documented slice from contract_test.go")
	}
	return verbs
}

// CAPABILITY: the SIP port floor is 33333 (the original beta bug was a doc
// claiming 5050). This pins the constant the docs are written against.
func TestContract_PortFloor(t *testing.T) {
	if serve.MinPort != 33333 {
		t.Errorf("serve.MinPort must be 33333 (SIP floor), got %d", serve.MinPort)
	}
}
