// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package deploy handles the installation and removal of system-level assets.
package deploy

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/core/ulm/catalog"
	"github.com/AmnisProject/amnis/internal/platform/atomicfs"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

// DefaultInitScriptDst is the production path for S96amnis.
var DefaultInitScriptDst = platform.KeeneticEntwarePaths().InitScript

// DefaultAIDomainsDst is the production path for the built-in curated AI & coding agents list.
var DefaultAIDomainsDst = platform.KeeneticEntwarePaths().ListFile("ai_domains.list")

// DefaultYouTubeDomainsDst is the production path for the built-in curated YouTube full list.
var DefaultYouTubeDomainsDst = platform.KeeneticEntwarePaths().ListFile("youtube_domains.list")

// DefaultTelegramDomainsDst is the production path for the built-in curated Telegram full list.
var DefaultTelegramDomainsDst = platform.KeeneticEntwarePaths().ListFile("telegram_domains.list")

// initScriptDst, aiDomainsDst, youtubeDomainsDst, and telegramDomainsDst allow overrides during testing.
var (
	initScriptDst      = DefaultInitScriptDst
	aiDomainsDst       = DefaultAIDomainsDst
	youtubeDomainsDst  = DefaultYouTubeDomainsDst
	telegramDomainsDst = DefaultTelegramDomainsDst
)

//go:embed keenetic/S96amnis
var initScript []byte

// SetInitScriptDst allows changing the destination path for tests.
func SetInitScriptDst(path string) {
	initScriptDst = path
}

// SetAIDomainsDst allows changing the built-in AI domains list destination path for tests.
func SetAIDomainsDst(path string) {
	aiDomainsDst = path
}

// SetYouTubeDomainsDst allows changing the built-in YouTube domains list destination path for tests.
func SetYouTubeDomainsDst(path string) {
	youtubeDomainsDst = path
}

// SetTelegramDomainsDst allows changing the built-in Telegram domains list destination path for tests.
func SetTelegramDomainsDst(path string) {
	telegramDomainsDst = path
}

// AIDomainsList writes the embedded curated AI & coding agents list to the router's config directory.
func AIDomainsList(ctx context.Context) error {
	return deployCatalogList(ctx, "deploy-ai-domains", "AI", "amnis-ai-dev", aiDomainsDst)
}

// YouTubeDomainsList writes the embedded curated YouTube full ecosystem list to the router's config directory.
func YouTubeDomainsList(ctx context.Context) error {
	return deployCatalogList(ctx, "deploy-youtube-domains", "YouTube", "amnis-youtube", youtubeDomainsDst)
}

// TelegramDomainsList writes the embedded curated Telegram full ecosystem list to the router's config directory.
func TelegramDomainsList(ctx context.Context) error {
	return deployCatalogList(ctx, "deploy-telegram-domains", "Telegram", "amnis-telegram", telegramDomainsDst)
}

func deployCatalogList(ctx context.Context, op, label, catalogID, dst string) error {
	data, err := catalog.MustLoad().ReadBuiltin(catalogID)
	if err != nil {
		return fmt.Errorf("deploy: read catalog list %s: %w", catalogID, err)
	}
	return writeEmbeddedList(ctx, op, label, dst, data)
}

func writeEmbeddedList(ctx context.Context, op, label, dst string, data []byte) error {
	l := logger.FromContext(ctx).WithComponent("deploy")

	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		l.Error("Failed to create parent directory for built-in domains list", slog.String("list", label), slog.Any(logger.KeyError, err))
		return fmt.Errorf("deploy: failed to create directory %s: %w", dir, err)
	}

	if err := atomicfs.WriteFile(dst, data, 0o644); err != nil {
		l.Error("Failed to write built-in domains list", slog.String("list", label), slog.Any(logger.KeyError, err))
		return fmt.Errorf("deploy: failed to write %s domains list to %s: %w", label, dst, err)
	}

	l.Info("Built-in domains list deployed", slog.String(logger.KeyOp, op), slog.String("list", label), slog.String("dst", dst))
	return nil
}

// InitScript writes the embedded S96amnis script to the router's init.d directory.
func InitScript(ctx context.Context) error {
	op := "deploy-init-script"
	l := logger.FromContext(ctx).WithComponent("deploy")
	l.Info("Starting init script deployment",
		slog.String(logger.KeyOp, op),
		slog.String(logger.KeyStage, "deploy"),
		slog.String("dst", initScriptDst))

	dir := filepath.Dir(initScriptDst)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		l.Error("Failed to create parent directory", logger.KeyError, err)
		return fmt.Errorf("deploy: failed to create directory %s: %w", dir, err)
	}

	// Write file atomically with executable bits
	if err := atomicfs.WriteFile(initScriptDst, initScript, 0o755); err != nil {
		l.Error("Failed to write init script", logger.KeyError, err)
		return fmt.Errorf("deploy: failed to write script to %s: %w", initScriptDst, err)
	}

	l.Info("Init script deployed successfully", slog.String(logger.KeyOp, op), slog.String("dst", initScriptDst))
	return nil
}

// SyncInitScriptIfExists updates an already-installed S96amnis script when its
// contents differ from the embedded script, avoiding unnecessary flash writes.
func SyncInitScriptIfExists(ctx context.Context) error {
	existing, err := os.ReadFile(initScriptDst)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("deploy: failed to read %s: %w", initScriptDst, err)
	}
	if bytes.Equal(existing, initScript) {
		return nil
	}
	return InitScript(ctx)
}

// RemoveInitScript deletes the Amnis init script from the system.
func RemoveInitScript(ctx context.Context) error {
	op := "remove-init-script"
	dst := initScriptDst
	log := logger.FromContext(ctx).WithComponent("deploy")

	if err := os.Remove(dst); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("deploy: failed to remove %s: %w", dst, err)
	}

	log.Info("Init script removed", slog.String(logger.KeyOp, op), slog.String("dst", dst))
	return nil
}
