// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package meta

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// TestPlatformIsolation enforces strict compile-time separation between Keenetic and OpenWrt
// targets across the entire transitive internal import graph, ensuring:
//   - cmd/amnis-wrt and internal/platform/openwrt never transitively pull keenetic, rci, or sysctx.
//   - cmd/amnis and internal/platform/keenetic never transitively pull openwrt.
//   - internal/core/* and internal/platform/api remain 100% vendor-neutral.
func TestPlatformIsolation(t *testing.T) {
	t.Parallel()

	graph := buildInternalImportGraph(t)

	rules := []struct {
		name      string
		roots     []string
		forbidden []string
	}{
		{
			name:  "openwrt_no_keenetic",
			roots: []string{"cmd/amnis-wrt", "internal/platform/openwrt"},
			forbidden: []string{
				"internal/platform/keenetic",
				"internal/platform/rci",
				"internal/platform/tui",
				"internal/sysctx",
			},
		},
		{
			name:  "keenetic_no_openwrt",
			roots: []string{"cmd/amnis", "internal/platform/keenetic"},
			forbidden: []string{
				"internal/platform/openwrt",
			},
		},
		{
			name:  "shared_core_api_and_cli_vendor_neutral",
			roots: []string{"internal/core", "internal/platform/api", "internal/cli", "internal/platform/termui"},
			forbidden: []string{
				"internal/platform/keenetic",
				"internal/platform/openwrt",
				"internal/platform/rci",
				"internal/platform/tui",
				"internal/sysctx",
			},
		},
	}

	for _, rule := range rules {
		t.Run(rule.name, func(t *testing.T) {
			t.Parallel()
			for pkg := range graph {
				if !matchesAnyPrefix(pkg, rule.roots) {
					continue
				}
				if path := findForbiddenPath(graph, pkg, rule.forbidden); len(path) > 0 {
					t.Errorf("platform isolation violation [%s]: %s", rule.name, strings.Join(path, " -> "))
				}
			}
		})
	}
}

func buildInternalImportGraph(t *testing.T) map[string]map[string]struct{} {
	t.Helper()
	fset := token.NewFileSet()
	graph := make(map[string]map[string]struct{})

	for _, file := range getGoFiles(t) {
		clean := filepath.ToSlash(file)
		if strings.HasSuffix(clean, "_test.go") {
			continue
		}
		rel := strings.TrimPrefix(clean, "../../")
		pkg := filepath.ToSlash(filepath.Dir(rel))
		if _, ok := graph[pkg]; !ok {
			graph[pkg] = make(map[string]struct{})
		}

		node, err := parser.ParseFile(fset, file, nil, parser.ImportsOnly)
		if err != nil {
			t.Errorf("failed to parse %s: %v", file, err)
			continue
		}
		for _, imp := range node.Imports {
			impPath := strings.Trim(imp.Path.Value, `"`)
			if !strings.HasPrefix(impPath, moduleRoot) {
				continue
			}
			target := strings.TrimPrefix(impPath, moduleRoot)
			graph[pkg][target] = struct{}{}
		}
	}
	return graph
}

func matchesAnyPrefix(pkg string, prefixes []string) bool {
	for _, p := range prefixes {
		if pkg == p || strings.HasPrefix(pkg, p+"/") {
			return true
		}
	}
	return false
}

func findForbiddenPath(graph map[string]map[string]struct{}, start string, forbidden []string) []string {
	type item struct {
		pkg  string
		path []string
	}
	visited := map[string]bool{start: true}
	queue := []item{{pkg: start, path: []string{start}}}

	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]

		for next := range graph[cur.pkg] {
			nextPath := append(append([]string(nil), cur.path...), next)
			if matchesAnyPrefix(next, forbidden) {
				return nextPath
			}
			if !visited[next] {
				visited[next] = true
				queue = append(queue, item{pkg: next, path: nextPath})
			}
		}
	}
	return nil
}
