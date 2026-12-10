// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"

	"github.com/AmnisProject/amnis/internal/cli"
	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/core/ulm"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

var customDomainsPath = platform.DefaultPaths().CustomDomainsFile

func runULM(ctx context.Context, args []string, cfg *config.AmnisConfig, mgr *config.Manager, ulmGuard ulm.StreamFetcher, l *logger.Logger) error {
	return cli.RunULM(ctx, args, cfg, mgr, ulmGuard, l, cli.ULMOptions{
		CustomDomainsPath: customDomainsPath,
		OnReload:          restartIfDaemonRunning,
	})
}

func newULMCoordinator(cfg *config.AmnisConfig, ulmGuard ulm.StreamFetcher, l *logger.Logger) *ulm.Coordinator {
	return cli.NewULMCoordinator(cfg, ulmGuard, l)
}

func addCustomDomain(entry string, mgr *config.Manager) error {
	return cli.AddCustomDomain(entry, customDomainsPath, mgr)
}

func removeCustomDomain(domain string) error {
	return cli.RemoveCustomDomain(domain, customDomainsPath)
}

func renderULMList(cfg *config.AmnisConfig) error {
	return cli.RenderULMList(cfg, customDomainsPath)
}
