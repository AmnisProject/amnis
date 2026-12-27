// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/devices"
	"github.com/AmnisProject/amnis/internal/core/dns"
	"github.com/AmnisProject/amnis/internal/core/supervisor"
	"github.com/AmnisProject/amnis/internal/core/telemetry"
	"github.com/AmnisProject/amnis/internal/core/ulm"
	"github.com/AmnisProject/amnis/internal/core/vpn"
	"github.com/AmnisProject/amnis/internal/platform/atomicfs"
	"github.com/AmnisProject/amnis/internal/platform/keenetic"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
	"github.com/AmnisProject/amnis/internal/platform/rci"
	"github.com/AmnisProject/amnis/internal/sysctx"
)

// runStart is the daemon entry point that orchestrates ULM, DNS Bridge, VPN, PBR, and telemetry.
func runStart(ctx context.Context, client rci.KeeneticClient, l *logger.Logger, cfg *config.AmnisConfig, cfgMgr *config.Manager, netMgr netstack.Manager, guard vpn.DataFetcher, ulmGuard ulm.StreamFetcher) error {
	l = l.WithComponent("core")
	l.Info("amnis daemon start sequence initiated",
		slog.String(logger.KeyOp, "daemon-start"),
		slog.String(logger.KeyStage, "bootstrap"))

	if sysctx.Get() == nil {
		return errors.New("system context not initialized")
	}

	report, err := keenetic.RunAudit(ctx, client)
	if err != nil {
		l.Error("audit failed during startup", logger.KeyError, err)
		return fmt.Errorf("start: audit failed: %w", err)
	}

	cleanupPID := manageDaemonPID(l)
	defer cleanupPID()

	runCtx, stopSignals := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	// 1. Pre-start kernel cleanup & hash:net IPSets (supports DNS /32 IPs, L3 CIDRs, and multi-profile routes).
	l.Info("executing pre-start reconciler", slog.String(logger.KeyOp, logger.OpReconcile))
	_ = netMgr.Firewall().Cleanup(runCtx)
	ensureRouteIPSets(runCtx, cfg, netMgr, nil, l)

	// 2. Intelligence Layer (ULM) with L3 CIDR sink wired directly into amnis_unlock.
	ensureInitScriptSynced(runCtx, l)
	ensureBuiltInAIList(runCtx, cfg, l)
	ulmCoord := newULMCoordinator(cfg, ulmGuard, l)
	ulmCoord.SetIPSetSink(netMgr.IPSet(), config.DefaultIPSetName)

	if errBoot := ulmCoord.Boot(runCtx, func() ulm.Engine { return ulm.NewRadixEngine(l.Logger) }); errBoot != nil {
		l.Warn("ULM boot from cache failed, starting with empty lists", logger.KeyError, errBoot)
	}
	go func() {
		if errRefresh := ulmCoord.RefreshAll(runCtx, func() ulm.Engine { return ulm.NewRadixEngine(l.Logger) }); errRefresh != nil {
			l.Warn("ULM background refresh warning", logger.KeyError, errRefresh)
		}
	}()

	// 3. Router hardening & NDM DoH provisioning.
	isPaused := isServicePaused()
	bridgeIface := cfg.Network.AnchorInterface
	if bridgeIface == "" {
		bridgeIface = report.SelectedBridge
	}
	netMgr.Firewall().SetAnchorBridge(keenetic.NormalizeBridgeName(bridgeIface))
	listenPort := cfg.DNS.ListenPort
	if listenPort <= 0 {
		listenPort = config.DefaultListenPort
	}

	if cfg.Network.DisableIPv6 {
		_ = client.SetIPv6State(runCtx, false)
		keenetic.DisableWANIPv6(runCtx, client)
	}
	doHURLs := resolveDoHURLs(cfg)
	_, _, dnsSnapshot, err := keenetic.ProvisionService(runCtx, client, report, doHURLs)
	if err != nil {
		return fmt.Errorf("start: provisioning failed: %w", err)
	}
	persistDNSSnapshot(cfgMgr, dnsSnapshot, l)

	// 4. Supervisor & Telemetry Hub.
	orchestrator := supervisor.NewManager(l, func(pCtx context.Context) (bool, error) {
		st, pErr := netMgr.PBR().Status(pCtx)
		return st.IsActive, pErr
	})
	hub := telemetry.NewHub(l)
	hub.Register(orchestrator)
	hub.Register(telemetry.NewSystemProvider())
	hub.Register(telemetry.NewIPSetProvider(telemetry.DefaultExec, config.DefaultIPSetName))
	hub.Register(telemetry.NewVPNProvider(keenetic.NewRCITunnelProbe(client)))

	devTracker := newDeviceTracker(client, netMgr, l)
	dnsBridge := dns.NewAmnisDNSBridge(ulmCoord, netMgr.IPSet(), l)
	dnsBridge.SetDeviceResolver(devTracker)
	configureDNSBridge(dnsBridge, cfg, listenPort)
	orchestrator.Register(dnsBridge)
	hub.Register(newDNSTelemetryProvider(dnsBridge))
	apiSrv := attachControlAPI(cfg, cfgMgr, hub, ulmCoord, devTracker, dnsBridge, client, netMgr, guard, orchestrator, l)
	vpnIface := registerVPNPayloads(runCtx, cfg, guard, l, client, netMgr, orchestrator)

	if isPaused {
		attachDeviceAccountant(runCtx, devTracker, netMgr, vpnIface)
		l.Warn("service starting in PAUSED state — traffic interception disabled",
			slog.String(logger.KeyOp, logger.OpStateChange))
		_ = keenetic.InstallNDMHook(runCtx, keenetic.HookConfig{Bridge: bridgeIface, Port: listenPort, Mode: "paused", VPNIface: vpnIface})
		if apiSrv != nil {
			if err := apiSrv.Start(runCtx); err != nil {
				l.Warn("control API failed to start in PAUSED state", slog.Any(logger.KeyError, err))
			}
		}
	} else {
		ensureRouteIPSets(runCtx, cfg, netMgr, nil, l)
		if err := orchestrator.Start(runCtx); err != nil {
			l.Error("orchestrator failed to start; rolling back kernel/RCI state", logger.KeyError, err)
			stopSignals()
			_ = orchestrator.Stop(context.Background())
			_ = netMgr.Firewall().Cleanup(context.Background())
			keenetic.DeprovisionServiceWithOptions(context.Background(), client, report.SelectedBridge, dnsSnapshot, keenetic.DeprovisionOptions{
				ClearDoH: len(doHURLs) > 0,
			})
			return fmt.Errorf("start: orchestrator failed: %w", err)
		}
		applyRouteMangleRules(runCtx, cfg, netMgr, l)
		_ = netMgr.Firewall().SetBlockQUIC(runCtx, cfg.Network.BlockQUIC)
		_ = devTracker.SyncKernel(runCtx, cfg.Devices)
		vpnIface = resolveActiveVPNIface(orchestrator, vpnIface)
		attachDeviceAccountant(runCtx, devTracker, netMgr, vpnIface)
		_ = keenetic.InstallNDMHook(runCtx, keenetic.HookConfig{Bridge: bridgeIface, Port: listenPort, Mode: config.DefaultDNSMode, VPNIface: vpnIface})
		go runPeriodicMaintenance(runCtx, cfgMgr, netMgr, ulmCoord, devTracker, l)
	}

	// Start telemetry tick loop after orchestrator + providers are fully active so the initial snapshot is live.
	go hub.TickLoop(runCtx, 60*time.Second)

	l.Info("amnis daemon is fully operational",
		slog.String(logger.KeyOp, logger.OpStateChange),
		slog.String("mode", config.DefaultDNSMode))

	<-runCtx.Done()
	// Cancel background goroutines (heartbeat, reconciler, maintenance) BEFORE teardown.
	stopSignals()

	l.Info("executing synchronous teardown", slog.String(logger.KeyOp, logger.OpTeardown))
	tearCtx, tearCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer tearCancel()
	_ = orchestrator.Stop(tearCtx)
	_ = netMgr.Firewall().Cleanup(tearCtx)

	l.Info("amnis daemon stopped", slog.String(logger.KeyOp, logger.OpStateChange))
	return nil
}

func manageDaemonPID(l *logger.Logger) func() {
	// When launched by S96amnis (start-stop-daemon -m), avoid racing on PID file ownership.
	if os.Getenv("AMNIS_MANAGED_PID") == "1" {
		return func() {}
	}
	pidFile := resolvePIDFile()
	if err := atomicfs.WriteFile(pidFile, []byte(strconv.Itoa(os.Getpid())+"\n"), 0o644); err != nil {
		l.Warn("failed to write pid file", logger.KeyError, err)
	}
	return func() { _ = os.Remove(pidFile) }
}

func resolveDoHURLs(cfg *config.AmnisConfig) []string {
	if cfg.DNS.LocalUpstream != "" {
		return nil
	}
	upstreams := cfg.DNS.Upstreams
	if cfg.DNS.ForceDoH && len(upstreams) == 0 {
		upstreams = config.DefaultDoHUpstreams()
	}
	urls := make([]string, 0, len(upstreams))
	for _, s := range upstreams {
		if s.URL != "" {
			urls = append(urls, s.URL)
		}
	}
	return urls
}

func persistDNSSnapshot(cfgMgr *config.Manager, snapshot []string, l *logger.Logger) {
	if cfgMgr == nil || len(snapshot) == 0 {
		return
	}
	if err := cfgMgr.Update(func(c *config.AmnisConfig) error {
		c.Network.BridgeDNSSnapshot = append([]string(nil), snapshot...)
		return nil
	}); err != nil {
		l.Warn("failed to persist bridge DNS snapshot", logger.KeyError, err)
	}
}

func isServicePaused() bool {
	data, err := os.ReadFile(amnisEnvPath)
	if err != nil {
		return false
	}
	return strings.Contains(string(data), "AMNIS_STATE=paused")
}

// runPeriodicMaintenance heals mangle/ipset after NDM firewall reloads and refreshes ULM every 6h.
// PBR table drift is owned exclusively by supervisor.Reconciler to avoid duplicate loops.
func runPeriodicMaintenance(ctx context.Context, cfgMgr *config.Manager, netMgr netstack.Manager, ulmCoord *ulm.Coordinator, devTracker *devices.Tracker, l *logger.Logger) {
	ruleTicker := time.NewTicker(60 * time.Second)
	ulmTicker := time.NewTicker(6 * time.Hour)
	defer ruleTicker.Stop()
	defer ulmTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ruleTicker.C:
			cfgMgr.ReloadIfModified()
			curCfg := cfgMgr.Get()
			ensureRouteIPSets(ctx, curCfg, netMgr, ulmCoord, l)
			applyRouteMangleRules(ctx, curCfg, netMgr, l)
			if devTracker != nil {
				_ = devTracker.SyncKernel(ctx, curCfg.Devices)
			}
		case <-ulmTicker.C:
			if err := ulmCoord.RefreshAll(ctx, func() ulm.Engine { return ulm.NewRadixEngine(l.Logger) }); err != nil {
				l.Warn("periodic ULM refresh warning", logger.KeyError, err)
			}
		}
	}
}
