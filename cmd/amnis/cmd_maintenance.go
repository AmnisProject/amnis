// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/devices"
	"github.com/AmnisProject/amnis/internal/core/diag"
	"github.com/AmnisProject/amnis/internal/core/ulm"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
)

const (
	mangleWatchdogInterval = 15 * time.Second
	reconcileDebounceDelay = 350 * time.Millisecond
	ulmRefreshInterval     = 6 * time.Hour
)

type maintenanceOptions struct {
	watchdogInterval time.Duration
	debounceDelay    time.Duration
	ulmInterval      time.Duration
	reloadConfig     func() (bool, *config.AmnisConfig)
	checkDrift       func(context.Context, *config.AmnisConfig) error
	onReconcile      func(context.Context, string)
	onULMRefresh     func(context.Context)
}

// runPeriodicMaintenance heals mangle/ipset/devices/S2S/BlockQUIC immediately on SIGUSR1
// from 100-amnis-dns (debounced) and via a 15s defense-in-depth drift watchdog.
// PBR table drift is owned exclusively by supervisor.Reconciler to avoid duplicate loops.
func runPeriodicMaintenance(
	ctx context.Context,
	reconcileCh <-chan os.Signal,
	cfgMgr *config.Manager,
	netMgr netstack.Manager,
	ulmCoord *ulm.Coordinator,
	devTracker *devices.Tracker,
	routeIfaces func() map[uint32]string,
	l *logger.Logger,
) {
	runMaintenanceLoop(ctx, reconcileCh, maintenanceOptions{
		watchdogInterval: mangleWatchdogInterval,
		debounceDelay:    reconcileDebounceDelay,
		ulmInterval:      ulmRefreshInterval,
		reloadConfig: func() (bool, *config.AmnisConfig) {
			changed := cfgMgr.ReloadIfModified()
			return changed, cfgMgr.Get()
		},
		checkDrift: diag.CheckKeeneticMangleDrift,
		onReconcile: func(rCtx context.Context, reason string) {
			curCfg := cfgMgr.Get()
			l.Info("reconciling firewall data plane",
				slog.String(logger.KeyOp, logger.OpReconcile),
				slog.String(logger.KeyReason, reason))
			ensureRouteIPSets(rCtx, curCfg, netMgr, ulmCoord, l)
			var ifaces map[uint32]string
			if routeIfaces != nil {
				ifaces = routeIfaces()
			}
			applyRouteMangleRules(rCtx, curCfg, netMgr, ifaces, l)
			_ = netMgr.Firewall().SetBlockQUIC(rCtx, curCfg.Network.BlockQUIC)
			if devTracker != nil {
				_ = devTracker.SyncKernel(rCtx, curCfg.Devices)
			}
		},
		onULMRefresh: func(rCtx context.Context) {
			if err := ulmCoord.RefreshAll(rCtx, func() ulm.Engine { return ulm.NewRadixEngine(l.Logger) }); err != nil {
				l.Warn("periodic ULM refresh warning", logger.KeyError, err)
			}
		},
	})
}

func runMaintenanceLoop(ctx context.Context, reconcileCh <-chan os.Signal, opts maintenanceOptions) {
	if opts.watchdogInterval <= 0 {
		opts.watchdogInterval = mangleWatchdogInterval
	}
	if opts.debounceDelay <= 0 {
		opts.debounceDelay = reconcileDebounceDelay
	}
	if opts.ulmInterval <= 0 {
		opts.ulmInterval = ulmRefreshInterval
	}

	ruleTicker := time.NewTicker(opts.watchdogInterval)
	ulmTicker := time.NewTicker(opts.ulmInterval)
	defer ruleTicker.Stop()
	defer ulmTicker.Stop()

	var debounceTimer *time.Timer
	var debounceCh <-chan time.Time
	stopDebounce := func() {
		if debounceTimer == nil {
			return
		}
		if !debounceTimer.Stop() {
			select {
			case <-debounceTimer.C:
			default:
			}
		}
		debounceTimer = nil
		debounceCh = nil
	}
	defer stopDebounce()

	for {
		select {
		case <-ctx.Done():
			return
		case <-reconcileCh:
			if debounceTimer == nil {
				debounceTimer = time.NewTimer(opts.debounceDelay)
				debounceCh = debounceTimer.C
			} else {
				if !debounceTimer.Stop() {
					select {
					case <-debounceTimer.C:
					default:
					}
				}
				debounceTimer.Reset(opts.debounceDelay)
			}
		case <-debounceCh:
			debounceTimer = nil
			debounceCh = nil
			if opts.onReconcile != nil {
				opts.onReconcile(ctx, "ndm-hook-sigusr1")
			}
		case <-ruleTicker.C:
			var changed bool
			var curCfg *config.AmnisConfig
			if opts.reloadConfig != nil {
				changed, curCfg = opts.reloadConfig()
			}
			switch {
			case changed:
				if opts.onReconcile != nil {
					opts.onReconcile(ctx, "config-reload")
				}
			case opts.checkDrift != nil && opts.checkDrift(ctx, curCfg) != nil:
				if opts.onReconcile != nil {
					opts.onReconcile(ctx, "mangle-drift-watchdog")
				}
			}
		case <-ulmTicker.C:
			if opts.onULMRefresh != nil {
				opts.onULMRefresh(ctx)
			}
		}
	}
}
