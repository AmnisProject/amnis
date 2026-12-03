package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/AmnisProject/amnis/internal/core/devices"
	"github.com/AmnisProject/amnis/internal/core/dns"
	"github.com/AmnisProject/amnis/internal/core/telemetry"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
	"github.com/AmnisProject/amnis/internal/platform/tui"
)

func attachDeviceAccountant(ctx context.Context, devTracker *devices.Tracker, netMgr netstack.Manager, vpnIface string) {
	ct := devices.NewConntrackAccountant("")
	if ct.Available() {
		devTracker.SetAccountant(ct)
		go ct.RunLoop(ctx, 5*time.Second)
		return
	}
	devTracker.SetAccountant(netstackDeviceAccountant{netMgr: netMgr, vpnIface: vpnIface})
}

func newDNSTelemetryProvider(dnsBridge *dns.AmnisDNSBridge) *telemetry.DNSProvider {
	return telemetry.NewDNSProvider(dnsBridge.Stats).WithExtendedStats(func() telemetry.DNSSnapshot {
		ext := dnsBridge.ExtendedStats()
		ups := make([]telemetry.DNSUpstreamStat, len(ext.Upstreams))
		for i, u := range ext.Upstreams {
			ups[i] = telemetry.DNSUpstreamStat{
				Target:       u.Target,
				Role:         u.Role,
				Queries:      u.Queries,
				AvgLatencyMs: u.AvgLatencyMs,
			}
		}
		return telemetry.DNSSnapshot{
			QueriesTotal:   ext.Queries,
			HitsTotal:      ext.Hits,
			BypassTotal:    ext.Bypass,
			DirectDevTotal: ext.DirectDev,
			BlockedAAAA:    ext.BlockedAAAA,
			AvgLatencyMs:   ext.AvgLatencyMs,
			Upstreams:      ups,
		}
	})
}

func shouldRunStartForeground(startArgs []string) bool {
	if os.Getenv("AMNIS_MANAGED_PID") == "1" {
		return true
	}
	if hasFlag(startArgs, "-f", "--foreground") {
		return true
	}
	_, err := os.Stat(serviceScriptPath)
	return err != nil
}

func runStartCommand(ctx context.Context, args []string, app *App) error {
	fs := flag.NewFlagSet("start", flag.ContinueOnError)
	var foreground bool
	fs.BoolVar(&foreground, "foreground", false, "Run daemon in the foreground instead of starting background init service")
	fs.BoolVar(&foreground, "f", false, "Alias for --foreground")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	if !foreground && os.Getenv("AMNIS_MANAGED_PID") != "1" {
		if _, err := os.Stat(serviceScriptPath); err == nil {
			if isProcessAlive(resolvePIDFile()) {
				renderLines("  " + tui.BadgeOK("Amnis daemon is already running (run 'amnis status' or 'amnis logs')"))
				return nil
			}
			if err := execServiceCommand("start"); err != nil {
				return err
			}
			renderLines("  " + tui.BadgeOK("Amnis daemon started in background (run 'amnis status' or 'amnis logs')"))
			return nil
		}
	}

	sigCtx, stopSig := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stopSig()
	if err := app.ensureSysCtxWithWait(sigCtx, app.rci(), 90*time.Second, 2*time.Second); err != nil {
		app.log.Error("amnis daemon bootstrap failed", slog.String(logger.KeyOp, logger.OpBootstrap), slog.Any(logger.KeyError, err))
		return err
	}
	cfg, mgr := app.config()
	if err := runStart(sigCtx, app.rci(), app.log, cfg, mgr, app.netstack(), app.astGuard(), app.astGuard()); err != nil {
		app.log.Error("amnis daemon exited with error", slog.String(logger.KeyOp, "daemon-start"), slog.Any(logger.KeyError, err))
		return err
	}
	return nil
}
