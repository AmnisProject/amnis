// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"github.com/AmnisProject/amnis/internal/cli"
	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/dns"
)

func runDNS(args []string, cfg *config.AmnisConfig, mgr *config.Manager) error {
	return cli.RunDNS(args, cfg, mgr, restartIfDaemonRunning)
}

func configureDNSBridge(bridge *dns.AmnisDNSBridge, cfg *config.AmnisConfig, listenPort int) {
	cli.ConfigureDNSBridge(bridge, cfg, listenPort, false)
}
