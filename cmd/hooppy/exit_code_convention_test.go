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
	"os"
	"path/filepath"
	"slices"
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

	checkLiteral := func(expr ast.Expr, path, function, action string) bool {
		spelling, ok := signedIntegerLiteral(expr)
		if !ok {
			return false
		}
		value, err := strconv.ParseInt(spelling, 0, 64)
		switch {
		case err != nil:
			violations = append(violations, fmt.Sprintf("%s: %s %s literal %s: %v",
				path, function, action, spelling, err))
		case !allowed[value]:
			violations = append(violations, fmt.Sprintf("%s: %s %s literal %s outside the convention {0, 1, 2}",
				path, function, action, spelling))
		}
		return true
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
				if checkLiteral(call.Args[0], path, fn.Name.Name, "passes to os.Exit") {
					osExitLiterals++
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
						checkLiteral(res, path, fn.Name.Name, "returns")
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

// signedIntegerLiteral unwraps parentheses and unary signs around an integer literal.
func signedIntegerLiteral(expr ast.Expr) (string, bool) {
	negative := false
	for {
		switch node := expr.(type) {
		case *ast.ParenExpr:
			expr = node.X
		case *ast.UnaryExpr:
			switch node.Op {
			case token.SUB:
				negative = !negative
			case token.ADD:
			default:
				return "", false
			}
			expr = node.X
		case *ast.BasicLit:
			if node.Kind != token.INT {
				return "", false
			}
			if negative {
				return "-" + node.Value, true
			}
			return node.Value, true
		default:
			return "", false
		}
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

// assertDocumentedExitCode compares a runner's observed status with its README
// row. Behavior tests independently assert the exact exit code for each case.
func assertDocumentedExitCode(t *testing.T, command string, code int) {
	t.Helper()
	readme, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(readme), "\n## Exit codes\n")
	if !ok {
		t.Fatal("README is missing the Exit codes section")
	}
	section, _, _ = strings.Cut(section, "\n## ")
	for _, line := range strings.Split(section, "\n") {
		columns := strings.Split(line, "|")
		if len(columns) < 4 || !slices.Contains(strings.Split(columns[1], "`"), command) {
			continue
		}
		codes, _, _ := strings.Cut(columns[2], " — ")
		if !slices.Contains(strings.FieldsFunc(codes, func(r rune) bool {
			return r == ' ' || r == ','
		}), strconv.Itoa(code)) {
			t.Errorf("README exit codes for %s (%s) omit observed exit code %d", command, strings.TrimSpace(codes), code)
		}
		return
	}
	t.Errorf("README exit code table is missing %s", command)
}
