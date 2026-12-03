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

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/diag"
	"github.com/AmnisProject/amnis/internal/core/dns"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/core/setup"
	"github.com/AmnisProject/amnis/internal/core/supervisor"
	"github.com/AmnisProject/amnis/internal/core/telemetry"
	"github.com/AmnisProject/amnis/internal/core/ulm"
	"github.com/AmnisProject/amnis/internal/core/ulm/catalog"
	"github.com/AmnisProject/amnis/internal/platform/atomicfs"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

func isDaemonCommand(cmdArgs []string) bool {
	if len(cmdArgs) == 0 || cmdArgs[0] != "start" {
		return false
	}
	return shouldRunStartForeground(cmdArgs[1:])
}

func shouldRunStartForeground(startArgs []string) bool {
	if hasFlag(startArgs, "-f", "--foreground") {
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
		if _, alive := diag.IsProcessAlive(platform.DefaultPaths().PIDFile); alive {
			renderLines("  " + badgeOK("Amnis daemon is already running (run 'amnis status' or 'amnis logs')"))
			return nil
		}
		if err := procd.Start(ctx); err != nil {
			return err
		}
		renderLines("  " + badgeOK("Amnis procd service started (run 'amnis status' or 'amnis logs')"))
		return nil
	}

	sigCtx, stopSig := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stopSig()

	if err := runDaemon(sigCtx, app); err != nil {
		app.log.Error("amnis-wrt daemon exited with error",
			slog.String(logger.KeyOp, "daemon-start"),
			slog.Any(logger.KeyError, err))
		return err
	}
	return nil
}

func runDaemon(ctx context.Context, app *App) error {
	l := app.log.WithComponent("core")
	l.Info("amnis-wrt daemon start sequence initiated",
		slog.String(logger.KeyOp, "daemon-start"),
		slog.String(logger.KeyStage, "bootstrap"))

	cfg, cfgMgr := app.config()
	netMgr := app.netstack()
	procd := app.procdService()
	dnsHook := app.dnsInterceptor()

	cleanupPID := manageDaemonPID(l)
	defer cleanupPID()

	runCtx, stopSignals := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	// 1. Pre-start cleanup of isolated `table inet amnis` & nft interval sets.
	l.Info("executing pre-start nftables reconciler", slog.String(logger.KeyOp, logger.OpReconcile))
	_ = netMgr.Firewall().Cleanup(runCtx)
	ensureRouteIPSets(runCtx, cfg, netMgr, nil, l)

	// 2. Keep procd init script and built-in ULM 2.0 catalog lists synced.
	if err := procd.SyncIfExists(runCtx); err != nil {
		l.Warn("failed to sync procd init script", slog.Any(logger.KeyError, err))
	}
	catalog.MustLoad().SyncConfigured(runCtx, cfg.ULM.Providers, l)

	ulmCoord := newULMCoordinator(cfg, app.astGuard(), l)
	ulmCoord.SetIPSetSink(netMgr.IPSet(), config.DefaultIPSetName)
	if err := ulmCoord.Boot(runCtx, func() ulm.Engine { return ulm.NewRadixEngine(l.Logger) }); err != nil {
		l.Warn("ULM boot from cache failed, starting with empty lists", slog.Any(logger.KeyError, err))
	}
	go func() {
		if err := ulmCoord.RefreshAll(runCtx, func() ulm.Engine { return ulm.NewRadixEngine(l.Logger) }); err != nil {
			l.Warn("ULM background refresh warning", slog.Any(logger.KeyError, err))
		}
	}()

	// 3. Bridge selection and optional IPv6 lockdown.
	anchorBridge := setup.NormalizeBridgeName(cfg.Network.AnchorInterface)
	netMgr.Firewall().SetAnchorBridge(anchorBridge)
	if cfg.Network.DisableIPv6 {
		_ = netMgr.Network().DisableIPv6(anchorBridge)
	}
	listenPort := cfg.DNS.ListenPort
	if listenPort <= 0 {
		listenPort = config.DefaultListenPort
	}

	// 4. Supervisor, Telemetry Hub, DNS Micro-Proxy, Control API, and VPN payloads.
	orchestrator := supervisor.NewManager(l, func(pCtx context.Context) (bool, error) {
		st, pErr := netMgr.PBR().Status(pCtx)
		return st.IsActive, pErr
	})
	hub := telemetry.NewHub(l)
	hub.Register(orchestrator)
	hub.Register(telemetry.NewSystemProvider())
	hub.Register(telemetry.NewIPSetProvider(telemetry.DefaultExec, config.DefaultIPSetName))
	hub.Register(telemetry.NewVPNProvider(nil))

	devTracker := app.newDeviceTracker()
	dnsBridge := dns.NewAmnisDNSBridge(ulmCoord, netMgr.IPSet(), l)
	dnsBridge.SetDeviceResolver(devTracker)
	configureOpenWrtDNSBridge(dnsBridge, cfg, listenPort)
	orchestrator.Register(dnsBridge)
	hub.Register(newDNSTelemetryProvider(dnsBridge))

	attachOpenWrtControlAPI(app, cfg, cfgMgr, hub, ulmCoord, devTracker, dnsBridge, anchorBridge, orchestrator)
	vpnIface := registerOpenWrtVPNPayloads(cfg, app.astGuard(), netMgr, orchestrator, l)
	attachDeviceAccountant(runCtx, devTracker, netMgr, vpnIface)

	if isServicePaused() {
		l.Warn("service starting in PAUSED state — traffic interception disabled",
			slog.String(logger.KeyOp, logger.OpStateChange))
		_ = dnsHook.RemoveHook(runCtx)
	} else {
		if err := dnsHook.InstallHook(runCtx, anchorBridge, listenPort); err != nil {
			l.Warn("failed to install nftables DNS DNAT hook", slog.Any(logger.KeyError, err))
		}
		ensureRouteIPSets(runCtx, cfg, netMgr, nil, l)
		applyRouteMangleRules(runCtx, cfg, netMgr, l)
		_ = netMgr.Firewall().SetBlockQUIC(runCtx, cfg.Network.BlockQUIC)
		_ = devTracker.SyncKernel(runCtx, cfg.Devices)

		if err := orchestrator.Start(runCtx); err != nil {
			l.Error("orchestrator failed to start; rolling back nftables state", slog.Any(logger.KeyError, err))
			stopSignals()
			_ = dnsHook.RemoveHook(context.Background())
			_ = netMgr.Firewall().Cleanup(context.Background())
			return fmt.Errorf("start: orchestrator failed: %w", err)
		}
		go runPeriodicMaintenance(runCtx, cfgMgr, netMgr, dnsHook, ulmCoord, devTracker, anchorBridge, listenPort, l)
	}

	go hub.TickLoop(runCtx, 60*time.Second)

	l.Info("amnis-wrt daemon is fully operational",
		slog.String(logger.KeyOp, logger.OpStateChange),
		slog.String(logger.KeyBridge, anchorBridge),
		slog.Int(logger.KeyPort, listenPort))

	<-runCtx.Done()
	stopSignals()

	l.Info("executing synchronous OpenWrt teardown", slog.String(logger.KeyOp, logger.OpTeardown))
	tearCtx, tearCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer tearCancel()
	_ = orchestrator.Stop(tearCtx)
	_ = dnsHook.RemoveHook(tearCtx)
	_ = netMgr.Firewall().Cleanup(tearCtx)

	l.Info("amnis-wrt daemon stopped", slog.String(logger.KeyOp, logger.OpStateChange))
	return nil
}

func manageDaemonPID(l *logger.Logger) func() {
	pidFile := platform.DefaultPaths().PIDFile
	if err := atomicfs.WriteFile(pidFile, []byte(strconv.Itoa(os.Getpid())+"\n"), 0o644); err != nil {
		l.Warn("failed to write pid file", slog.Any(logger.KeyError, err))
	}
	return func() { _ = os.Remove(pidFile) }
}
