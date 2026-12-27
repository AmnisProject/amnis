// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/diag"
	"github.com/AmnisProject/amnis/internal/core/vpn"
	"github.com/AmnisProject/amnis/internal/platform/keenetic/keeneticvpn"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
	"github.com/AmnisProject/amnis/internal/platform/network"
	"github.com/AmnisProject/amnis/internal/platform/rci"
	"github.com/AmnisProject/amnis/internal/sysctx"
)

// Build metadata injected by GoReleaser -ldflags.
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

// App lazily initializes CLI dependencies so offline commands (version, update, collect, logs)
// never stall waiting for Keenetic RCI sockets.
type App struct {
	log         *logger.Logger
	sysctxDebug string

	cfgOnce    sync.Once
	cfgMgr     *config.Manager
	cfg        *config.AmnisConfig
	rciOnce    sync.Once
	rciClient  *rci.Client
	netOnce    sync.Once
	netMgr     netstack.Manager
	guardOnce  sync.Once
	guard      *network.AstGuard
	vpnOnce    sync.Once
	vpnStore   *vpn.Store
	sysctxOnce sync.Once
}

func newApp(l *logger.Logger, sysctxDebug string) *App {
	return &App{log: l, sysctxDebug: sysctxDebug}
}

func (a *App) config() (*config.AmnisConfig, *config.Manager) {
	a.cfgOnce.Do(func() {
		a.cfgMgr = config.NewManager(a.log)
		cfg, err := a.cfgMgr.Load("")
		if err != nil {
			a.log.Warn("failed to load config, using defaults", slog.Any(logger.KeyError, err))
			cfg = config.Default()
		}
		a.cfg = cfg
	})
	return a.cfg, a.cfgMgr
}

func (a *App) rci() *rci.Client {
	a.rciOnce.Do(func() {
		a.rciClient = rci.NewClient(a.log)
	})
	return a.rciClient
}

func (a *App) netstack() netstack.Manager {
	a.netOnce.Do(func() {
		a.netMgr = netstack.NewManager(a.log, netstack.NewIPSetManager(a.log))
	})
	return a.netMgr
}

func (a *App) astGuard() *network.AstGuard {
	a.guardOnce.Do(func() {
		a.guard = network.NewAstGuard(a.log, network.NewDefaultPolicy())
	})
	return a.guard
}

func (a *App) vpnStoreInstance() *vpn.Store {
	a.vpnOnce.Do(func() {
		cfg, _ := a.config()
		a.vpnStore = vpn.NewStore(cfg.Payload.VPNProfilesDir, a.astGuard(), a.log)
	})
	return a.vpnStore
}

func (a *App) registerNativeTunnelResolver() {
	diag.SetNativeTunnelResolver(func(connID string) (string, bool) {
		ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		defer cancel()
		return keeneticvpn.ResolveOwnedKernelInterface(ctx, a.rci(), connID)
	})
}

func (a *App) ensureSysCtx(ctx context.Context) {
	a.sysctxOnce.Do(func() {
		probeCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
		defer cancel()
		if err := sysctx.Init(probeCtx, a.rci(), a.log); err != nil {
			a.log.Warn("sysctx bootstrap warning", slog.Any(logger.KeyError, err))
		}
		if a.sysctxDebug != "" && sysctx.Get() != nil {
			_ = sysctx.Get().SaveDebug(a.sysctxDebug)
		}
	})
}

// ensureSysCtxWithWait retries sysctx.Init until Keenetic HTTP RCI (127.0.0.1:79) becomes ready.
// On router cold boot / firmware upgrade, Entware rc.unslung frequently starts S96amnis before
// nginx/NDM binds port 79; waiting prevents silent daemon death and leaves no stale PID.
func (a *App) ensureSysCtxWithWait(ctx context.Context, client rci.KeeneticClient, timeout, interval time.Duration) error {
	if sysctx.Get() != nil {
		return nil
	}
	if interval <= 0 {
		interval = 2 * time.Second
	}
	if timeout <= 0 {
		timeout = 90 * time.Second
	}

	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var lastErr error
	for attempt := 1; ; attempt++ {
		if err := sysctx.Init(waitCtx, client, a.log); err == nil {
			if a.sysctxDebug != "" && sysctx.Get() != nil {
				_ = sysctx.Get().SaveDebug(a.sysctxDebug)
			}
			return nil
		} else {
			lastErr = err
		}

		if attempt == 1 || attempt%5 == 0 {
			a.log.Warn("waiting for Keenetic RCI (127.0.0.1:79) to become ready",
				slog.String(logger.KeyOp, logger.OpBootstrap),
				slog.Int(logger.KeyRetry, attempt),
				slog.Any(logger.KeyError, lastErr))
		}

		timer := time.NewTimer(interval)
		select {
		case <-waitCtx.Done():
			timer.Stop()
			return fmt.Errorf("RCI did not become ready within %s (last error: %w): %w", timeout, lastErr, waitCtx.Err())
		case <-timer.C:
		}
	}
}
