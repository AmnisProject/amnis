// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package meta

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loadCanonicalLoggerKeys(t *testing.T) map[string]bool {
	t.Helper()
	keys := map[string]bool{
		"component": true,
	}
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, "../../internal/platform/logger/constants.go", nil, 0)
	if err != nil {
		t.Fatalf("failed to parse logger/constants.go: %v", err)
	}
	ast.Inspect(node, func(n ast.Node) bool {
		vs, ok := n.(*ast.ValueSpec)
		if !ok {
			return true
		}
		for i, name := range vs.Names {
			if !strings.HasPrefix(name.Name, "Key") || i >= len(vs.Values) {
				continue
			}
			if lit, ok := vs.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
				keys[strings.Trim(lit.Value, `"`)] = true
			}
		}
		return true
	})
	return keys
}

// TestLoggingRules enforces structured logging standards across production code:
// 1. No fmt.Print* or log.Print* outside human-facing render/print functions.
// 2. Fails on AST parse errors instead of silently skipping files.
// 3. Supports strict key auditing when AMNIS_STRICT_KEYS=1 (with proper *Context offset).
func TestLoggingRules(t *testing.T) {
	t.Parallel()
	strictKeys := os.Getenv("AMNIS_STRICT_KEYS") == "1"
	allowedKeys := loadCanonicalLoggerKeys(t)

	for _, path := range getGoFiles(t) {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		node, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			t.Errorf("failed to parse %s: %v", path, err)
			continue
		}

		ast.Inspect(node, func(n ast.Node) bool {
			if fn, ok := n.(*ast.FuncDecl); ok {
				name := fn.Name.Name
				if isHumanSinkFunc(name) {
					return false
				}
			}

			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			x, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}

			if (x.Name == "fmt" && strings.HasPrefix(sel.Sel.Name, "Print")) ||
				(x.Name == "log" && strings.HasPrefix(sel.Sel.Name, "Print")) {
				t.Errorf("Forbidden call found in %s: %s.%s", filepath.ToSlash(path), x.Name, sel.Sel.Name)
			}

			if strictKeys {
				if startIdx, ok := slogKeyStartIndex(sel.Sel.Name); ok {
					checkSlogArgs(t, path, call.Args, startIdx, allowedKeys)
				}
			}
			return true
		})
	}
}

func isHumanSinkFunc(name string) bool {
	return name == "Usage" ||
		strings.HasPrefix(name, "print") ||
		strings.HasPrefix(name, "render") ||
		name == "Render" ||
		name == "RenderTable" ||
		name == "runStatus"
}

func slogKeyStartIndex(method string) (int, bool) {
	switch method {
	case "Info", "Warn", "Error", "Debug":
		return 1, true
	case "InfoContext", "WarnContext", "ErrorContext", "DebugContext":
		return 2, true
	default:
		return 0, false
	}
}

func checkSlogArgs(t *testing.T, path string, args []ast.Expr, startIdx int, allowed map[string]bool) {
	t.Helper()
	for i := startIdx; i < len(args); i += 2 {
		if lit, ok := args[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
			key := strings.Trim(lit.Value, `"`)
			if !allowed[key] {
				t.Errorf("Prohibited logger key %q found in %s. Use internal/platform/logger/constants.go", key, path)
			}
		}
	}
}
