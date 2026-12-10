// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"log/slog"
	"strings"
	"sync"

	"github.com/AmnisProject/amnis/internal/cli"
	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/devices"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/core/setup"
	"github.com/AmnisProject/amnis/internal/core/vpn"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
	"github.com/AmnisProject/amnis/internal/platform/network"
	"github.com/AmnisProject/amnis/internal/platform/openwrt"
)

// App lazily wires OpenWrt platform adapters with zero Keenetic/RCI dependencies.
type App struct {
	log *logger.Logger

	cfgOnce   sync.Once
	cfgMgr    *config.Manager
	cfg       *config.AmnisConfig
	netOnce   sync.Once
	netMgr    netstack.Manager
	guardOnce sync.Once
	guard     *network.AstGuard
	vpnOnce   sync.Once
	vpnStore  *vpn.Store
	procdOnce sync.Once
	procd     *openwrt.ProcdService
	dnsOnce   sync.Once
	dnsHook   *openwrt.DNSInterceptor
	hostOnce  sync.Once
	hosts     *openwrt.HostDiscovery
}

func newApp(l *logger.Logger) *App { return &App{log: l} }

func (a *App) config() (*config.AmnisConfig, *config.Manager) {
	a.cfgOnce.Do(func() {
		a.cfgMgr = config.NewManager(a.log)
		cfg, err := a.cfgMgr.Load("")
		if err != nil {
			a.log.Warn("failed to load config, using OpenWrt defaults", slog.Any(logger.KeyError, err))
			cfg = config.Default()
		}
		a.cfg = cfg
	})
	if cur := a.cfgMgr.Get(); cur != nil {
		return cur, a.cfgMgr
	}
	return a.cfg, a.cfgMgr
}

func (a *App) netstack() netstack.Manager {
	a.netOnce.Do(func() { a.netMgr = openwrt.NewNetstackManager(a.log) })
	return a.netMgr
}

func (a *App) astGuard() *network.AstGuard {
	a.guardOnce.Do(func() { a.guard = network.NewAstGuard(a.log, network.NewDefaultPolicy()) })
	return a.guard
}

func (a *App) vpnStoreInstance() *vpn.Store {
	a.vpnOnce.Do(func() {
		cfg, _ := a.config()
		a.vpnStore = vpn.NewStore(cfg.Payload.VPNProfilesDir, a.astGuard(), a.log)
	})
	return a.vpnStore
}

func (a *App) procdService() *openwrt.ProcdService {
	a.procdOnce.Do(func() { a.procd = openwrt.NewProcdService(a.log) })
	return a.procd
}

func (a *App) dnsInterceptor() *openwrt.DNSInterceptor {
	a.dnsOnce.Do(func() { a.dnsHook = openwrt.NewDNSInterceptor(a.log) })
	return a.dnsHook
}

func (a *App) hostDiscovery() *openwrt.HostDiscovery {
	a.hostOnce.Do(func() { a.hosts = openwrt.NewHostDiscovery() })
	return a.hosts
}

func (a *App) newDeviceTracker() *devices.Tracker {
	return devices.NewTracker(a.hostDiscovery(), cli.NetstackDeviceApplier{NetMgr: a.netstack()}, a.log)
}

func (a *App) newSetupService(mgr *config.Manager) *setup.Service {
	procd := a.procdService()
	dnsHook := a.dnsInterceptor()
	return setup.NewService(setup.Deps{
		ConfigMgr: mgr,
		Log:       a.log,
		EnvPath:   platform.DefaultPaths().EnvFile,
		InstallHook: func(hCtx context.Context, spec setup.HookSpec) error {
			if strings.EqualFold(spec.Mode, "paused") {
				return dnsHook.RemoveHook(hCtx)
			}
			return dnsHook.InstallHook(hCtx, spec.Bridge, spec.Port)
		},
		DeployInit: procd.Install,
		StartService: func(sCtx context.Context) error {
			if procd.IsInstalled() {
				_ = procd.Enable(sCtx)
				return procd.Restart(sCtx)
			}
			return nil
		},
	})
}
