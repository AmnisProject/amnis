// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/AmnisProject/amnis/internal/cli"
	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/diag"
	"github.com/AmnisProject/amnis/internal/core/dns"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/core/setup"
	"github.com/AmnisProject/amnis/internal/core/supervisor"
	"github.com/AmnisProject/amnis/internal/core/telemetry"
	"github.com/AmnisProject/amnis/internal/core/ulm"
	"github.com/AmnisProject/amnis/internal/platform/atomicfs"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/openwrt"
	"github.com/AmnisProject/amnis/internal/platform/termui"
)

func isDaemonCommand(cmdArgs []string) bool {
	if len(cmdArgs) == 0 || cmdArgs[0] != "start" {
		return false
	}
	if cli.HasFlag(cmdArgs[1:], "-f", "--foreground") {
		return true
	}
	_, err := os.Stat(platform.DefaultPaths().InitScript)
	return err != nil
}

func runStartCommand(ctx context.Context, args []string, app *App) error {
	fs := flag.NewFlagSet("start", flag.ContinueOnError)
	var foreground bool
	fs.BoolVar(&foreground, "foreground", false, "Run daemon in the foreground instead of starting procd service")
	fs.BoolVar(&foreground, "f", false, "Alias for --foreground")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	procd := app.procdService()
	if !foreground && procd.IsInstalled() {
		if _, alive := diag.IsProcessAlive(cli.ResolvePIDFile()); alive {
			cli.RenderLines("  " + termui.BadgeOK("Amnis daemon is already running (run 'amnis status' or 'amnis logs')"))
			return nil
		}
		if err := procd.Start(ctx); err != nil {
			return err
		}
		cli.RenderLines("  " + termui.BadgeOK("Amnis procd service started (run 'amnis status' or 'amnis logs')"))
		return nil
	}

	sigCtx, stopSig := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stopSig()
	if err := runDaemon(sigCtx, app); err != nil {
		app.log.Error("amnis-wrt daemon exited with error", slog.String(logger.KeyOp, "daemon-start"), slog.Any(logger.KeyError, err))
		return err
	}
	return nil
}

func runDaemon(ctx context.Context, app *App) error {
	l := app.log.WithComponent("core")
	l.Info("amnis-wrt daemon start sequence initiated", slog.String(logger.KeyOp, "daemon-start"), slog.String(logger.KeyStage, "bootstrap"))

	cfg, cfgMgr := app.config()
	netMgr := app.netstack()
	procd := app.procdService()
	dnsHook := app.dnsInterceptor()

	pidFile := cli.ResolvePIDFile()
	if err := atomicfs.WriteFile(pidFile, []byte(strconv.Itoa(os.Getpid())+"\n"), 0o644); err != nil {
		l.Warn("failed to write pid file", slog.Any(logger.KeyError, err))
	}
	defer func() { _ = os.Remove(pidFile) }()
	readyFile := platform.DefaultPaths().ReadyFile
	_ = os.Remove(readyFile)
	defer func() { _ = os.Remove(readyFile) }()

	runCtx, stopSignals := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	_ = netMgr.Firewall().Cleanup(runCtx)
	cli.EnsureRouteIPSets(runCtx, cfg, netMgr, nil, l)
	if err := procd.SyncIfExists(runCtx); err != nil {
		l.Warn("failed to sync procd init script", slog.Any(logger.KeyError, err))
	}
	if err := procd.InstallLuCI(runCtx); err != nil {
		l.Warn("failed to sync OpenWrt LuCI launcher", slog.Any(logger.KeyError, err))
	}
	cfg = cli.MigrateAndSyncBuiltInLists(runCtx, cfgMgr, cfg, l)

	ulmCoord := cli.NewULMCoordinator(cfg, app.astGuard(), l)
	ulmCoord.SetIPSetSink(netMgr.IPSet(), config.DefaultIPSetName)
	if err := ulmCoord.Boot(runCtx, func() ulm.Engine { return ulm.NewRadixEngine(l.Logger) }); err != nil {
		l.Warn("ULM boot from cache failed, starting with empty lists", slog.Any(logger.KeyError, err))
	}
	go func() {
		if err := ulmCoord.RefreshAll(runCtx, func() ulm.Engine { return ulm.NewRadixEngine(l.Logger) }); err != nil {
			l.Warn("ULM background refresh warning", slog.Any(logger.KeyError, err))
		}
	}()

	anchorBridge := setup.NormalizeBridgeName(cfg.Network.AnchorInterface)
	netMgr.Firewall().SetAnchorBridge(anchorBridge)
	if cfg.Network.DisableIPv6 {
		_ = netMgr.Network().DisableIPv6(anchorBridge)
	}
	listenPort := diag.ListenPort(cfg)

	orchestrator := supervisor.NewManager(l, func(pCtx context.Context) (bool, error) {
		st, pErr := netMgr.PBR().Status(pCtx)
		return st.IsActive, pErr
	})
	hub := telemetry.NewHub(l)
	hub.Register(orchestrator)
	hub.Register(telemetry.NewSystemProvider())
	hub.Register(telemetry.NewNFTSetProvider(telemetry.DefaultExec, openwrt.NFTTableName, config.DefaultIPSetName))
	hub.Register(telemetry.NewVPNProvider(nil))

	devTracker := app.newDeviceTracker()
	dnsBridge := dns.NewAmnisDNSBridge(ulmCoord, netMgr.IPSet(), l)
	dnsBridge.SetDeviceResolver(devTracker)
	cli.ConfigureDNSBridge(dnsBridge, cfg, listenPort, true)
	orchestrator.Register(dnsBridge)
	hub.Register(cli.NewDNSTelemetryProvider(dnsBridge))

	apiSrv := attachOpenWrtControlAPI(app, cfg, cfgMgr, hub, ulmCoord, devTracker, dnsBridge, anchorBridge, orchestrator)
	if apiSrv != nil {
		_ = atomicfs.WriteFile(openwrt.LuCIWebUIPortFile, []byte(strconv.Itoa(cfg.WebUI.EffectivePort())+"\n"), 0o644)
		defer func() { _ = os.Remove(openwrt.LuCIWebUIPortFile) }()
	} else {
		_ = os.Remove(openwrt.LuCIWebUIPortFile)
	}
	vpnIface := registerOpenWrtVPNPayloads(cfg, app.astGuard(), netMgr, orchestrator, l)
	cli.AttachDeviceAccountant(runCtx, devTracker, netMgr, vpnIface)

	if isServicePaused() {
		l.Warn("service starting in PAUSED state — traffic interception disabled", slog.String(logger.KeyOp, logger.OpStateChange))
		_ = dnsHook.RemoveHook(runCtx)
		if apiSrv != nil {
			if err := apiSrv.Start(runCtx); err != nil {
				l.Warn("control API failed to start in PAUSED state", slog.Any(logger.KeyError, err))
			}
		}
	} else {
		routeIfaces := func() map[uint32]string {
			return cli.ResolveRouteInterfaces(cfgMgr.Get(), orchestrator, vpnIface)
		}
		cli.EnsureRouteIPSets(runCtx, cfg, netMgr, nil, l)
		cli.ApplyRouteMangleRulesWithIfaces(runCtx, cfg, netMgr, nil, routeIfaces(), l)
		_ = netMgr.Firewall().SetBlockQUIC(runCtx, cfg.Network.BlockQUIC)
		_ = devTracker.SyncKernel(runCtx, cfg.Devices)

		if err := orchestrator.Start(runCtx); err != nil {
			stopSignals()
			_ = dnsHook.RemoveHook(context.Background())
			_ = netMgr.Firewall().Cleanup(context.Background())
			return fmt.Errorf("start: orchestrator failed: %w", err)
		}
		if err := dnsHook.InstallHook(runCtx, anchorBridge, listenPort); err != nil {
			l.Warn("failed to install nftables DNS DNAT hook", slog.Any(logger.KeyError, err))
		}
		go runPeriodicMaintenance(runCtx, cfgMgr, netMgr, dnsHook, ulmCoord, devTracker, routeIfaces, anchorBridge, listenPort, l)
	}

	go hub.TickLoop(runCtx, 60*time.Second)
	if err := atomicfs.WriteFile(readyFile, []byte(strconv.Itoa(os.Getpid())+"\n"), 0o644); err != nil {
		l.Warn("failed to write readiness marker", slog.Any(logger.KeyError, err))
	}
	l.Info("amnis-wrt daemon is fully operational", slog.String(logger.KeyOp, logger.OpStateChange), slog.String(logger.KeyBridge, anchorBridge), slog.Int(logger.KeyPort, listenPort))

	<-runCtx.Done()
	_ = os.Remove(readyFile)
	stopSignals()
	tearCtx, tearCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer tearCancel()
	_ = orchestrator.Stop(tearCtx)
	_ = dnsHook.RemoveHook(tearCtx)
	_ = netMgr.Firewall().Cleanup(tearCtx)
	return nil
}
