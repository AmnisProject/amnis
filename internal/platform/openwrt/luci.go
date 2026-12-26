// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package openwrt

import (
	"context"
	_ "embed"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/AmnisProject/amnis/internal/platform/atomicfs"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

//go:embed luci/luci-app-amnis.json
var luciMenuJSON []byte

//go:embed luci/luci-app-amnis.acl.json
var luciACLJSON []byte

//go:embed luci/amnis.view.js
var luciViewJS []byte

// LuCIWebUIPortFile stores the active LAN WebUI port (non-secret) for the LuCI launcher view.
const LuCIWebUIPortFile = "/var/run/amnis-webui.port"

type luciFile struct {
	rel  string
	data []byte
}

func luciAssets() []luciFile {
	return []luciFile{
		{rel: "usr/share/luci/menu.d/luci-app-amnis.json", data: luciMenuJSON},
		{rel: "usr/share/rpcd/acl.d/luci-app-amnis.json", data: luciACLJSON},
		{rel: "www/luci-static/resources/view/amnis/index.js", data: luciViewJS},
	}
}

// InstallLuCI deploys the lightweight LuCI launcher view (Services -> Amnis) when LuCI is present.
// On headless OpenWrt routers without LuCI installed, this is a safe no-op.
func (s *ProcdService) InstallLuCI(ctx context.Context) error {
	return s.installLuCIAt(ctx, "/")
}

func (s *ProcdService) installLuCIAt(ctx context.Context, root string) error {
	luciStaticDir := filepath.Join(root, "www", "luci-static")
	luciMenuDir := filepath.Join(root, "usr", "share", "luci", "menu.d")
	if _, err1 := os.Stat(luciStaticDir); err1 != nil {
		if _, err2 := os.Stat(luciMenuDir); err2 != nil {
			return nil
		}
	}

	for _, f := range luciAssets() {
		dst := filepath.Join(root, f.rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return fmt.Errorf("luci: mkdir %s: %w", filepath.Dir(dst), err)
		}
		if err := atomicfs.WriteFile(dst, f.data, 0o644); err != nil {
			return fmt.Errorf("luci: write %s: %w", dst, err)
		}
	}
	clearLuCICache(root)
	if root == "/" {
		if _, err := os.Stat("/etc/init.d/rpcd"); err == nil {
			_, _ = s.exec.Run(ctx, "/etc/init.d/rpcd", "reload")
		}
	}
	s.log.Info("deployed OpenWrt LuCI launcher (Services -> Amnis)",
		slog.String(logger.KeyOp, "deploy-luci"))
	return nil
}

// RemoveLuCI removes the LuCI launcher assets and flushes the LuCI menu cache.
func (s *ProcdService) RemoveLuCI() {
	s.removeLuCIAt("/")
}

func (s *ProcdService) removeLuCIAt(root string) {
	for _, f := range luciAssets() {
		_ = os.Remove(filepath.Join(root, f.rel))
	}
	_ = os.Remove(filepath.Join(root, "www", "luci-static", "resources", "view", "amnis"))
	clearLuCICache(root)
}

func clearLuCICache(root string) {
	pattern := filepath.Join(root, "tmp", "luci-indexcache*")
	if matches, err := filepath.Glob(pattern); err == nil {
		for _, m := range matches {
			_ = os.Remove(m)
		}
	}
}
