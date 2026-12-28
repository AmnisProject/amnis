// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/AmnisProject/amnis/internal/cli"
	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/devices"
	"github.com/AmnisProject/amnis/internal/core/dns"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/core/supervisor"
	"github.com/AmnisProject/amnis/internal/core/telemetry"
	"github.com/AmnisProject/amnis/internal/core/ulm"
	"github.com/AmnisProject/amnis/internal/core/vpn"
	"github.com/AmnisProject/amnis/internal/platform/api"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
	"github.com/AmnisProject/amnis/internal/platform/openwrt"
	"github.com/AmnisProject/amnis/internal/platform/updater"
	"github.com/AmnisProject/amnis/internal/platform/webui"
	"github.com/AmnisProject/amnis/pkg/parsers"
)

func attachOpenWrtControlAPI(
	app *App, cfg *config.AmnisConfig, cfgMgr *config.Manager, hub *telemetry.Hub,
	ulmCoord *ulm.Coordinator, devTracker *devices.Tracker, dnsBridge *dns.AmnisDNSBridge,
	anchorBridge string, orchestrator *supervisor.Manager,
) *api.Server {
	if cfg == nil || !cfg.WebUI.Enabled {
		return nil
	}
	hub.EnableHistory(120)
	srv := api.NewServer(&api.Deps{
		ConfigMgr: cfgMgr, Hub: hub, ULMCoord: ulmCoord, ULMFetcher: app.astGuard(), DevTracker: devTracker,
		DNSBridge: dnsBridge, VPNStore: app.vpnStoreInstance(),
		Platform: openwrt.NewAPIController(app.netstack(), anchorBridge),
		NetMgr:   app.netstack(),
		FailoverState: func() *vpn.FailoverState {
			for _, p := range orchestrator.Payloads() {
				if fc, ok := p.(*vpn.FailoverController); ok {
					st := fc.State()
					return &st
				}
			}
			return nil
		},
		RouteIfaces: func() map[uint32]string {
			return cli.ResolveRouteInterfaces(cfgMgr.Get(), orchestrator, "")
		},
		Updater: updater.NewService(&updater.Config{
			CurrentVersion: version, RepoURL: updater.DefaultReleaseRepo,
			ArchivePrefix: "amnis-wrt", ChecksumName: "checksums-openwrt.txt",
			RestartService: func(rCtx context.Context) error {
				_ = os.Remove(platform.DefaultPaths().ReadyFile)
				return app.procdService().Restart(rCtx)
			},
			Log: app.log,
		}),
		StaticHandler: webui.Handler(),
		ServiceAction: func(sCtx context.Context, action string) error { return runService(sCtx, []string{action}, app) },
		IsPaused:      isServicePaused, PIDFile: cli.ResolvePIDFile(), Version: version, Log: app.log,
	})
	dnsBridge.SetEventSink(srv.Broker().PublishDNS)
	orchestrator.Register(srv)
	return srv
}

func registerOpenWrtVPNPayloads(cfg *config.AmnisConfig, fetcher vpn.DataFetcher, netMgr netstack.Manager, orchestrator *supervisor.Manager, l *logger.Logger) string {
	store := vpn.NewStore(cfg.Payload.VPNProfilesDir, fetcher, l)
	userspaceIdx, primaryIface := 0, ""
	for i := range cfg.Connections {
		conn := &cfg.Connections[i]
		if !conn.Enabled {
			continue
		}
		pol := config.ResolveRoutePolicy(conn.RouteID)
		data, err := store.Get(conn.Profile)
		if err != nil {
			l.Error("failed to load vpn profile", slog.String(logger.KeyPath, conn.Profile), slog.Any(logger.KeyError, err))
			continue
		}
		tCfg, err := parsers.Parse(string(data), l.Logger)
		if err != nil {
			l.Error("failed to parse vpn profile", slog.String(logger.KeyPath, conn.Profile), slog.Any(logger.KeyError, err))
			continue
		}
		effCfg, err := vpn.EffectiveTransportConfig(tCfg, conn.Relay)
		if err != nil {
			l.Error("invalid relay config for vpn profile", slog.String(logger.KeyPath, conn.Profile), slog.Any(logger.KeyError, err))
			continue
		}
		uv := vpn.NewUserspaceProvisioner(conn.ID, netMgr, l)
		ifaceName := "awg0"
		if vpn.IsValidUserspaceIface(conn.Interface) {
			ifaceName = conn.Interface
		} else if userspaceIdx > 0 {
			ifaceName = fmt.Sprintf("awg%d", userspaceIdx)
		}
		uv.SetInterfaceName(ifaceName)
		userspaceIdx++
		uv.SetRouteID(pol.RouteID)
		uv.SetConfig(effCfg)
		orchestrator.Register(cli.WrapWithFailover(conn, store, tCfg, uv, l))
		if primaryIface == "" {
			primaryIface = ifaceName
		}
	}
	return primaryIface
}

func runPeriodicMaintenance(ctx context.Context, cfgMgr *config.Manager, netMgr netstack.Manager, dnsHook *openwrt.DNSInterceptor, ulmCoord *ulm.Coordinator, devTracker *devices.Tracker, routeIfaces func() map[uint32]string, anchorBridge string, listenPort int, l *logger.Logger) {
	ruleTicker, ulmTicker := time.NewTicker(60*time.Second), time.NewTicker(6*time.Hour)
	defer ruleTicker.Stop()
	defer ulmTicker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ruleTicker.C:
			cfgMgr.ReloadIfModified()
			curCfg := cfgMgr.Get()
			cli.EnsureRouteIPSets(ctx, curCfg, netMgr, ulmCoord, l)
			var ifaces map[uint32]string
			if routeIfaces != nil {
				ifaces = routeIfaces()
			}
			cli.ApplyRouteMangleRulesWithIfaces(ctx, curCfg, netMgr, nil, ifaces, l)
			_ = dnsHook.InstallHook(ctx, anchorBridge, listenPort)
			if devTracker != nil {
				_ = devTracker.SyncKernel(ctx, curCfg.Devices)
			}
		case <-ulmTicker.C:
			if err := ulmCoord.RefreshAll(ctx, func() ulm.Engine { return ulm.NewRadixEngine(l.Logger) }); err != nil {
				l.Warn("periodic ULM refresh warning", slog.Any(logger.KeyError, err))
			}
		}
	}
}
