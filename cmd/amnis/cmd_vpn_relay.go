// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"github.com/AmnisProject/amnis/internal/cli"
	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/vpn"
)

func runVPNRelay(args []string, mgr *config.Manager) error {
	return cli.RunVPNRelay(args, mgr, restartIfDaemonRunning)
}

func parseVPNSetArgs(args []string) (source string, relay *config.RelayConfig, err error) {
	return cli.ParseVPNSetArgs(args)
}

func detectEmbeddedRelay(store *vpn.Store, filename string) *config.RelayConfig {
	return cli.DetectEmbeddedRelay(store, filename)
}
