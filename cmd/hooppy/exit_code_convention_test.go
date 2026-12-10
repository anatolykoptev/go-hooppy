package main

// TestExitCodeLiteralsAreWithinConvention pins the CLI exit-code convention
// documented in README.md ("Exit codes"): 0 = complete, 1 = error, 2 =
// partial. The set of functions is DERIVED by parsing this package's
// non-test sources with go/parser — never hand-listed, so a new command's
// runner is covered the moment it exists. Two literal sources are checked:
//
//   - every integer literal in a `return` statement of a function whose name
//     starts with "run" and whose single result is `int` (the runners whose
//     value main hands to os.Exit), and
//   - every literal argument of an `os.Exit(...)` call.
//
// Each must be one of {0, 1, 2}; the failure message names the offending
// function and the literal.
//
// Mutation: changing one `return 1` in a run function to `return 3` (e.g. in
// runListSearchPosts in list.go) turns this test RED by assertion, naming
// runListSearchPosts and the literal 3. A compile error is NOT the mutation
// signal — `return 3` compiles, the assertion catches it.

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestExitCodeLiteralsAreWithinConvention(t *testing.T) {
	allowed := map[int64]bool{0: true, 1: true, 2: true}

	fset := token.NewFileSet()
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("glob cmd/hooppy sources: %v", err)
	}

	runFuncs := 0
	osExitLiterals := 0
	var violations []string

	report := func(format string, args ...interface{}) {
		violations = append(violations, fmt.Sprintf(format, args...))
	}

	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}

		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}

			// 1. os.Exit(<integer literal>) in any function of the package.
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "Exit" {
					return true
				}
				pkg, ok := sel.X.(*ast.Ident)
				if !ok || pkg.Name != "os" || len(call.Args) != 1 {
					return true
				}
				lit, ok := call.Args[0].(*ast.BasicLit)
				if !ok || lit.Kind != token.INT {
					return true
				}
				v, perr := strconv.ParseInt(lit.Value, 10, 64)
				if perr != nil {
					return true
				}
				osExitLiterals++
				if !allowed[v] {
					report("%s: %s calls os.Exit(%s) — literal %d is outside the convention {0, 1, 2}",
						path, fn.Name.Name, lit.Value, v)
				}
				return true
			})

			// 2. Integer literals returned from run* functions with an int result.
			if !strings.HasPrefix(fn.Name.Name, "run") || !returnsInt(fn.Type) {
				continue
			}
			runFuncs++
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.FuncLit, *ast.FuncDecl:
					// Nested functions have their own scope; do not attribute
					// their returns to the enclosing runner.
					return false
				case *ast.ReturnStmt:
					for _, res := range n.Results {
						lit, ok := res.(*ast.BasicLit)
						if !ok || lit.Kind != token.INT {
							continue
						}
						v, perr := strconv.ParseInt(lit.Value, 10, 64)
						if perr != nil {
							continue
						}
						if !allowed[v] {
							report("%s: %s returns %s — literal %d is outside the convention {0, 1, 2}",
								path, fn.Name.Name, lit.Value, v)
						}
					}
				}
				return true
			})
		}
	}

	// Guard against a vacuous pass: the pin must actually see the package.
	if runFuncs == 0 {
		t.Fatal("no run* functions with an int result found — the pin is not seeing the package")
	}
	if osExitLiterals == 0 {
		t.Fatal("no os.Exit literal found — the pin is not seeing the package")
	}

	if len(violations) > 0 {
		t.Errorf("exit-code convention violated (0 = complete, 1 = error, 2 = partial; see README.md \"Exit codes\"):\n  %s",
			strings.Join(violations, "\n  "))
	}
}

// returnsInt reports whether a function signature has exactly one result of
// type `int` — the shape of the CLI exit-code runners.
func returnsInt(ft *ast.FuncType) bool {
	if ft.Results == nil || len(ft.Results.List) != 1 {
		return false
	}
	id, ok := ft.Results.List[0].Type.(*ast.Ident)
	return ok && id.Name == "int"
}
