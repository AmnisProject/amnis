// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package openwrt

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/platform/atomicfs"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

//go:embed amnis.init
var procdInitScript []byte

var _ platform.ServiceLifecycle = (*ProcdService)(nil)

// ProcdService manages the native OpenWrt procd init script (`/etc/init.d/amnis`).
type ProcdService struct {
	initPath string
	exec     Commander
	log      *logger.Logger
}

// NewProcdService constructs a procd lifecycle manager targeting OpenWrtPaths().InitScript.
func NewProcdService(l *logger.Logger) *ProcdService {
	if l == nil {
		l = logger.NewDiscard()
	}
	return &ProcdService{
		initPath: platform.OpenWrtPaths().InitScript,
		exec:     realCommander{},
		log:      l.WithComponent("openwrt-procd"),
	}
}

// InitPath returns the filesystem path of the procd init script.
func (s *ProcdService) InitPath() string { return s.initPath }

// IsInstalled reports whether the procd init script exists on disk.
func (s *ProcdService) IsInstalled() bool {
	_, err := os.Stat(s.initPath)
	return err == nil
}

// Install atomically writes the embedded procd init script with 0755 permissions.
func (s *ProcdService) Install(ctx context.Context) error {
	if err := os.MkdirAll(filepath.Dir(s.initPath), 0o755); err != nil {
		return fmt.Errorf("procd: mkdir %s: %w", filepath.Dir(s.initPath), err)
	}
	if err := atomicfs.WriteFile(s.initPath, procdInitScript, 0o755); err != nil {
		return fmt.Errorf("procd: write %s: %w", s.initPath, err)
	}
	_ = s.InstallLuCI(ctx)
	s.log.Info("deployed OpenWrt procd init script",
		slog.String(logger.KeyOp, "deploy-init-script"),
		slog.String(logger.KeyPath, s.initPath))
	return nil
}

// SyncIfExists updates an installed init script only when its content differs from the embedded copy.
func (s *ProcdService) SyncIfExists(ctx context.Context) error {
	existing, err := os.ReadFile(s.initPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("procd: read %s: %w", s.initPath, err)
	}
	if bytes.Equal(existing, procdInitScript) {
		return nil
	}
	return s.Install(ctx)
}

// Remove disables and deletes the procd init script and optional LuCI launcher assets.
func (s *ProcdService) Remove(ctx context.Context) error {
	if s.IsInstalled() {
		_, _ = s.exec.Run(ctx, s.initPath, "disable")
	}
	s.RemoveLuCI()
	if err := os.Remove(s.initPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("procd: remove %s: %w", s.initPath, err)
	}
	return nil
}

// Action runs an init.d action (start, stop, restart, reload, enable, disable).
func (s *ProcdService) Action(ctx context.Context, action string) error {
	if _, err := s.exec.Run(ctx, s.initPath, action); err != nil {
		return fmt.Errorf("procd: %s %s: %w", s.initPath, action, err)
	}
	return nil
}

// Start launches the procd service.
func (s *ProcdService) Start(ctx context.Context) error { return s.Action(ctx, "start") }

// Stop stops the procd service.
func (s *ProcdService) Stop(ctx context.Context) error { return s.Action(ctx, "stop") }

// Restart restarts the procd service.
func (s *ProcdService) Restart(ctx context.Context) error { return s.Action(ctx, "restart") }

// Enable registers the service for boot autostart.
func (s *ProcdService) Enable(ctx context.Context) error { return s.Action(ctx, "enable") }
