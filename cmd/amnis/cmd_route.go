// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"net/netip"

	"github.com/AmnisProject/amnis/internal/cli"
	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/platform/keenetic"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
)

var localLANPrefixes = func(bridge string) []netip.Prefix {
	return config.LocalInterfacePrefixes(keenetic.NormalizeBridgeName(bridge))
}

func runRoute(args []string, cfg *config.AmnisConfig, mgr *config.Manager) error {
	return cli.RunRoute(args, cfg, mgr, localLANPrefixes, restartIfDaemonRunning)
}

func applySiteToSiteSubnets(ctx context.Context, cfg *config.AmnisConfig, netMgr netstack.Manager, l *logger.Logger) {
	cli.ApplySiteToSiteSubnets(ctx, cfg, netMgr, localLANPrefixes, l)
}
