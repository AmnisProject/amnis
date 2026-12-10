// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package meta

import (
	"bufio"
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	maxLines   = 250
	moduleRoot = "github.com/AmnisProject/amnis/"
)

func getGoFiles(t *testing.T) []string {
	t.Helper()
	var files []string
	err := filepath.Walk("../../", func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			name := info.Name()
			if name == "vendor" || name == ".git" || name == "input" || name == "node_modules" || name == ".vitepress" || name == "dist" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(path, ".go") && !strings.Contains(path, "vendor") && !strings.Contains(path, "/input/") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("failed to walk directory: %v", err)
	}
	return files
}

func TestGranularityConstraint(t *testing.T) {
	t.Parallel()
	for _, file := range getGoFiles(t) {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		b, err := os.ReadFile(file)
		if err != nil {
			t.Errorf("failed to read %s: %v", file, err)
			continue
		}
		scanner := bufio.NewScanner(bytes.NewReader(b))
		lineCount := 0
		inLicenseHeader := true
		for scanner.Scan() {
			txt := strings.TrimSpace(scanner.Text())
			if inLicenseHeader {
				if strings.HasPrefix(txt, "// Copyright") || strings.HasPrefix(txt, "// SPDX-License-Identifier:") || txt == "" {
					continue
				}
				inLicenseHeader = false
			}
			lineCount++
		}
		if err := scanner.Err(); err != nil {
			t.Errorf("scanner error in %s: %v", file, err)
			continue
		}
		if lineCount > maxLines {
			t.Errorf("File %s has %d lines, exceeding maximum allowed (%d lines) [GRANULARITY_CONSTRAINT]", file, lineCount, maxLines)
		}
	}
}

func TestLoggingFormatConstraint(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	for _, file := range getGoFiles(t) {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		node, err := parser.ParseFile(fset, file, nil, parser.ParseComments)
		if err != nil {
			t.Errorf("failed to parse %s: %v", file, err)
			continue
		}
		ast.Inspect(node, func(n ast.Node) bool {
			callExpr, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			selExpr, ok := callExpr.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			ident, ok := selExpr.X.(*ast.Ident)
			if ok && ident.Name == "slog" && selExpr.Sel.Name == "NewJSONHandler" {
				t.Errorf("File %s uses prohibited slog.NewJSONHandler [LOGFMT_ONLY]", file)
			}
			return true
		})
	}
}

// TestDependencyInversion enforces clean layering between internal/core and internal/platform.
func TestDependencyInversion(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()

	alwaysForbiddenInCore := []string{
		moduleRoot + "internal/platform/tui",
		moduleRoot + "internal/platform/deploy",
		moduleRoot + "internal/platform/keenetic",
		moduleRoot + "internal/platform/openwrt",
		moduleRoot + "internal/platform/rci",
		moduleRoot + "internal/platform/api",
		moduleRoot + "internal/platform/webui",
	}
	// Default-deny netstack/rci imports across all internal/core/* packages except internal/core/vpn
	// (which legitimately orchestrates netstack PBR/interface wiring for userspace tunnels).
	netstackAllowedInCore := []string{
		"internal/core/vpn/",
	}
	forbiddenInPureDomain := []string{
		moduleRoot + "internal/platform/rci",
		moduleRoot + "internal/platform/netstack",
	}

	for _, file := range getGoFiles(t) {
		cleanPath := filepath.ToSlash(file)
		if !strings.Contains(cleanPath, "internal/core/") || strings.HasSuffix(cleanPath, "_test.go") {
			continue
		}

		node, err := parser.ParseFile(fset, file, nil, parser.ImportsOnly)
		if err != nil {
			t.Errorf("failed to parse %s: %v", file, err)
			continue
		}

		isPureDomain := true
		for _, dir := range netstackAllowedInCore {
			if strings.Contains(cleanPath, dir) {
				isPureDomain = false
				break
			}
		}

		for _, imp := range node.Imports {
			impPath := strings.Trim(imp.Path.Value, `"`)
			for _, bad := range alwaysForbiddenInCore {
				if impPath == bad || strings.HasPrefix(impPath, bad+"/") {
					t.Errorf("File %s violates DIP: core must not import %s", file, impPath)
				}
			}
			if isPureDomain {
				for _, bad := range forbiddenInPureDomain {
					if impPath == bad || strings.HasPrefix(impPath, bad+"/") {
						t.Errorf("File %s violates DIP: pure domain package must not import %s", file, impPath)
					}
				}
			}
		}
	}
}

// TestMIPSAtomicAlignment ensures every 64-bit atomic field (atomic.Int64 / atomic.Uint64)
// appears at the top of its struct (before any non-64-bit fields) to prevent SIGBUS on 32-bit MIPS.
func TestMIPSAtomicAlignment(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()

	for _, file := range getGoFiles(t) {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		node, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			t.Errorf("failed to parse %s: %v", file, err)
			continue
		}
		ast.Inspect(node, func(n ast.Node) bool {
			ts, ok := n.(*ast.TypeSpec)
			if !ok {
				return true
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok || st.Fields == nil {
				return true
			}
			seenNonAtomic64 := false
			for _, field := range st.Fields.List {
				if isAtomic64Field(field.Type) {
					if seenNonAtomic64 {
						t.Errorf("Struct %s in %s has 64-bit atomic field after non-64-bit field [MIPS32 SIGBUS risk]", ts.Name.Name, file)
					}
				} else {
					seenNonAtomic64 = true
				}
			}
			return true
		})
	}
}

func isAtomic64Field(expr ast.Expr) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok || pkg.Name != "atomic" {
		return false
	}
	return sel.Sel.Name == "Int64" || sel.Sel.Name == "Uint64"
}

// TestNoProdMocks bans mock_*.go or *_mock.go files outside _test.go and internal/testutil/.
func TestNoProdMocks(t *testing.T) {
	t.Parallel()
	for _, file := range getGoFiles(t) {
		clean := filepath.ToSlash(file)
		if strings.HasSuffix(clean, "_test.go") || strings.Contains(clean, "internal/testutil/") {
			continue
		}
		base := filepath.Base(clean)
		if strings.HasPrefix(base, "mock_") || strings.HasSuffix(base, "_mock.go") {
			t.Errorf("Production mock file prohibited outside internal/testutil/: %s", file)
		}
	}
}

// TestNolintJustification requires every //nolint directive in production code to include a reason.
func TestNolintJustification(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	for _, file := range getGoFiles(t) {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		node, err := parser.ParseFile(fset, file, nil, parser.ParseComments)
		if err != nil {
			t.Errorf("failed to parse %s: %v", file, err)
			continue
		}
		for _, cg := range node.Comments {
			for _, c := range cg.List {
				text := strings.TrimSpace(c.Text)
				if !strings.HasPrefix(text, "//nolint") {
					continue
				}
				// Require an inline "// <reason>" explanation after the directive.
				rest := strings.TrimPrefix(text, "//nolint")
				if !strings.Contains(rest, "//") {
					t.Errorf("Unjustified //nolint in %s (%s): append '// <reason>'", file, text)
				}
			}
		}
	}
}
