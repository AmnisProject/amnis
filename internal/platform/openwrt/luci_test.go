// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package openwrt

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

func TestLuCIAssets_ValidJSONAndSPDX(t *testing.T) {
	t.Parallel()

	var menu map[string]any
	if err := json.Unmarshal(luciMenuJSON, &menu); err != nil {
		t.Fatalf("invalid luci menu json: %v", err)
	}
	if _, ok := menu["admin/services/amnis"]; !ok {
		t.Fatalf("expected admin/services/amnis menu entry, got %+v", menu)
	}

	var acl map[string]any
	if err := json.Unmarshal(luciACLJSON, &acl); err != nil {
		t.Fatalf("invalid luci acl json: %v", err)
	}
	if _, ok := acl["luci-app-amnis"]; !ok {
		t.Fatalf("expected luci-app-amnis ACL entry, got %+v", acl)
	}
	if strings.Contains(string(luciACLJSON), "amnis.json") {
		t.Fatal("Zero-Trust violation: LuCI ACL must never grant read access to amnis.json")
	}
	if !strings.Contains(string(luciViewJS), "window.open") {
		t.Fatal("LuCI launcher view should open Amnis WebUI in a new tab")
	}
}

func TestProcdService_InstallAndRemoveLuCI(t *testing.T) {
	t.Parallel()

	svc := NewProcdService(logger.NewDiscard())

	// Headless router without LuCI directories: safe no-op.
	headlessRoot := t.TempDir()
	if err := svc.installLuCIAt(t.Context(), headlessRoot); err != nil {
		t.Fatalf("installLuCIAt headless failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(headlessRoot, "usr", "share", "luci", "menu.d", "luci-app-amnis.json")); !os.IsNotExist(err) {
		t.Fatal("expected no LuCI files written on headless OpenWrt")
	}

	// Router with LuCI present: deploys 3 files and clears indexcache.
	luciRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(luciRoot, "www", "luci-static"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(luciRoot, "tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	cacheFile := filepath.Join(luciRoot, "tmp", "luci-indexcache.en.json")
	if err := os.WriteFile(cacheFile, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := svc.installLuCIAt(t.Context(), luciRoot); err != nil {
		t.Fatalf("installLuCIAt failed: %v", err)
	}
	for _, f := range luciAssets() {
		if _, err := os.Stat(filepath.Join(luciRoot, f.rel)); err != nil {
			t.Errorf("missing deployed LuCI file %s: %v", f.rel, err)
		}
	}
	if _, err := os.Stat(cacheFile); !os.IsNotExist(err) {
		t.Error("expected luci-indexcache to be cleared on install")
	}

	svc.removeLuCIAt(luciRoot)
	for _, f := range luciAssets() {
		if _, err := os.Stat(filepath.Join(luciRoot, f.rel)); !os.IsNotExist(err) {
			t.Errorf("expected LuCI file %s removed", f.rel)
		}
	}
}
