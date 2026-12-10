// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package meta

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const expectedSPDX = "SPDX-License-Identifier: AGPL-3.0-only"

// TestAGPLLicenseFixation enforces that every first-party source file carries the
// GNU AGPL-3.0-only SPDX identifier and that release/package manifests stay aligned.
func TestAGPLLicenseFixation(t *testing.T) {
	t.Parallel()

	repoRoot := "../.."
	if raw, err := os.ReadFile(filepath.Join(repoRoot, "LICENSE")); err != nil || !strings.Contains(string(raw), "GNU AFFERO GENERAL PUBLIC LICENSE") {
		t.Fatalf("LICENSE file missing or does not contain GNU AGPL-3.0 text: %v", err)
	}

	sourceExts := map[string]bool{".go": true, ".ts": true, ".svelte": true, ".sh": true}
	extraScripts := map[string]bool{
		filepath.Clean("../../internal/platform/deploy/keenetic/S96amnis"): true,
		filepath.Clean("../../internal/platform/openwrt/amnis.init"):       true,
	}

	err := filepath.Walk(repoRoot, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if info.IsDir() {
			switch info.Name() {
			case ".git", "node_modules", "vendor", "dist", ".vitepress", "bin", "testdata":
				return filepath.SkipDir
			}
			return nil
		}
		clean := filepath.Clean(path)
		ext := filepath.Ext(clean)
		if !sourceExts[ext] && !extraScripts[clean] {
			return nil
		}
		// Skip VitePress config files outside application source if any.
		if strings.HasPrefix(clean, filepath.Clean("../../docs")) {
			return nil
		}
		if !hasSPDXHeader(clean) {
			t.Errorf("missing %q header in %s", expectedSPDX, clean)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk repo for license check: %v", err)
	}

	// Verify package manifests, IPK build scripts, and GoReleaser archive LICENSE bundling.
	checks := []struct {
		rel  string
		want string
	}{
		{"web/package.json", `"license": "AGPL-3.0-only"`},
		{"docs/package.json", `"license": "AGPL-3.0-only"`},
		{"scripts/build-ipk.sh", "License: AGPL-3.0-only"},
		{"scripts/build-openwrt-ipk.sh", "License: AGPL-3.0-only"},
		{".goreleaser.amd64.yaml", "- LICENSE"},
		{".goreleaser.arm64.yaml", "- LICENSE"},
		{".goreleaser.mipsle.yaml", "- LICENSE"},
		{".goreleaser.openwrt.yaml", "- LICENSE"},
	}
	for _, chk := range checks {
		raw, rErr := os.ReadFile(filepath.Join(repoRoot, chk.rel))
		if rErr != nil {
			t.Errorf("read %s: %v", chk.rel, rErr)
			continue
		}
		if !strings.Contains(string(raw), chk.want) {
			t.Errorf("%s missing required AGPL metadata %q", chk.rel, chk.want)
		}
	}
}

func hasSPDXHeader(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()

	scanner := bufio.NewScanner(f)
	for i := 0; i < 10 && scanner.Scan(); i++ {
		if strings.Contains(scanner.Text(), expectedSPDX) {
			return true
		}
	}
	return false
}
