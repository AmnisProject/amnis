// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package catalog

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/platform/atomicfs"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

// WriteIfChanged atomically writes data to dst only when the file is missing or differs,
// avoiding unnecessary NAND flash wear on Keenetic routers.
func WriteIfChanged(dst string, data []byte) (bool, error) {
	if existing, err := os.ReadFile(dst); err == nil && bytes.Equal(existing, data) {
		return false, nil
	}
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, fmt.Errorf("catalog: create dir %s: %w", dir, err)
	}
	if err := atomicfs.WriteFile(dst, data, 0o644); err != nil {
		return false, fmt.Errorf("catalog: write %s: %w", dst, err)
	}
	return true, nil
}

// SyncBuiltin deploys a single built-in list to its canonical LocalPath (or dstOverride when non-empty).
func (c *Catalog) SyncBuiltin(_ context.Context, id, dstOverride string) error {
	entry, ok := c.ByID(id)
	if !ok {
		return fmt.Errorf("catalog: unknown built-in list %q", id)
	}
	data, err := c.ReadBuiltin(id)
	if err != nil {
		return err
	}
	dst := entry.ResolvedLocalPath()
	if dstOverride != "" {
		dst = dstOverride
	}
	if dst == "" {
		return fmt.Errorf("catalog: built-in list %q has empty destination path", id)
	}
	_, err = WriteIfChanged(dst, data)
	return err
}

// NormalizeBuiltinProviderPaths rewrites legacy split-path built-in provider URLs
// (e.g. `/opt/etc/amnis/lists/amnis-ru-bypass.list`) in-place to the canonical
// platform path returned by Entry.ResolvedLocalPath(). Returns true if any entry changed.
func (c *Catalog) NormalizeBuiltinProviderPaths(providers []config.ProviderConfig) bool {
	changed := false
	for i := range providers {
		entry, ok := c.ByID(providers[i].ID)
		if !ok {
			entry, ok = c.ByLocalPath(providers[i].URL)
		}
		if !ok || entry.Kind != KindBuiltin {
			continue
		}
		dst := entry.ResolvedLocalPath()
		if dst != "" && providers[i].URL != dst {
			providers[i].URL = dst
			changed = true
		}
	}
	return changed
}

// MigrateBuiltinProviderPaths persists normalized built-in provider paths to disk
// when legacy paths (such as `/opt/etc/amnis/lists/*.list`) are detected in amnis.json.
func (c *Catalog) MigrateBuiltinProviderPaths(mgr *config.Manager, l *logger.Logger) bool {
	if mgr == nil || mgr.Get() == nil {
		return false
	}
	cur := mgr.Get().ULM.Providers
	needsMigration := false
	for i := range cur {
		entry, ok := c.ByID(cur[i].ID)
		if !ok {
			entry, ok = c.ByLocalPath(cur[i].URL)
		}
		if ok && entry.Kind == KindBuiltin {
			if dst := entry.ResolvedLocalPath(); dst != "" && cur[i].URL != dst {
				needsMigration = true
				break
			}
		}
	}
	if !needsMigration {
		return false
	}
	if err := mgr.Update(func(cfg *config.AmnisConfig) error {
		c.NormalizeBuiltinProviderPaths(cfg.ULM.Providers)
		return nil
	}); err != nil {
		if l != nil {
			l.Warn("failed to persist normalized built-in list paths", slog.Any(logger.KeyError, err))
		}
		return false
	}
	if l != nil {
		l.Info("migrated legacy built-in ULM list paths to canonical ConfigDir",
			slog.String(logger.KeyOp, logger.OpBootstrap))
	}
	return true
}

// SyncConfigured ensures every built-in list referenced by cfg.ULM.Providers exists on disk.
// Files previously updated by a verified SHA-256 OTA feed (marked via <path>.ota) are preserved.
func (c *Catalog) SyncConfigured(ctx context.Context, providers []config.ProviderConfig, l *logger.Logger) {
	c.NormalizeBuiltinProviderPaths(providers)
	seen := make(map[string]bool, len(providers))
	for _, p := range providers {
		entry, ok := c.ByID(p.ID)
		if !ok {
			entry, ok = c.ByLocalPath(p.URL)
		}
		if !ok || entry.Kind != KindBuiltin || seen[entry.ID] {
			continue
		}
		seen[entry.ID] = true

		dst := entry.ResolvedLocalPath()
		if dst == "" {
			continue
		}
		if _, err := os.Stat(dst); err == nil {
			if _, otaErr := os.Stat(dst + ".ota"); otaErr == nil {
				continue
			}
		}
		if err := c.SyncBuiltin(ctx, entry.ID, dst); err != nil && l != nil {
			l.Warn("failed to sync built-in catalog list",
				slog.String(logger.KeyProvider, entry.ID),
				slog.String(logger.KeyPath, dst),
				slog.Any(logger.KeyError, err))
		}
	}
}
