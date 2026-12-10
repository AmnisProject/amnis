// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"github.com/AmnisProject/amnis/internal/cli"
	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/supervisor"
	"github.com/AmnisProject/amnis/internal/core/vpn"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/pkg/parsers"
)

func wrapWithFailover(
	conn *config.ActiveConnection,
	store *vpn.Store,
	primaryCfg *parsers.TransportConfig,
	target vpn.FailoverTarget,
	l *logger.Logger,
) supervisor.Payload {
	return cli.WrapWithFailover(conn, store, primaryCfg, target, l)
}

func runVPNFailover(args []string, cfg *config.AmnisConfig, mgr *config.Manager) error {
	return cli.RunVPNFailover(args, cfg, mgr, restartIfDaemonRunning)
}
