// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package meta

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestNoHardcodedOptPaths enforces that Keenetic Entware "/opt/..." filesystem paths
// live exclusively in internal/core/platform/paths.go, internal/platform/keenetic/,
// or cmd/amnis-testbench/, preventing platform path leakage into shared core/UI/CLI code.
func TestNoHardcodedOptPaths(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()

	allowed := []string{
		"internal/core/platform/paths.go",
		"internal/platform/keenetic/",
		"cmd/amnis-testbench/",
	}

	for _, file := range getGoFiles(t) {
		clean := filepath.ToSlash(file)
		if strings.HasSuffix(clean, "_test.go") {
			continue
		}
		if isAllowedOptPathFile(clean, allowed) {
			continue
		}

		node, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			t.Errorf("failed to parse %s: %v", file, err)
			continue
		}

		ast.Inspect(node, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			val, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			if strings.Contains(val, "/opt/") {
				pos := fset.Position(lit.Pos())
				t.Errorf("%s:%d hardcodes Entware path %q; use internal/core/platform.DefaultPaths() [NO_HARDCODED_OPT_PATHS]",
					clean, pos.Line, val)
			}
			return true
		})
	}
}

func isAllowedOptPathFile(cleanPath string, allowed []string) bool {
	for _, prefix := range allowed {
		if strings.Contains(cleanPath, prefix) {
			return true
		}
	}
	return false
}
