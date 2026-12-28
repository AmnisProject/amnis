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
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/platform/atomicfs"
	"github.com/AmnisProject/amnis/internal/platform/keenetic"
	"github.com/AmnisProject/amnis/internal/platform/keenetic/keeneticvpn"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
	"github.com/AmnisProject/amnis/internal/platform/rci"
	"github.com/AmnisProject/amnis/internal/platform/tui"
)

var (
	serviceScriptPath = platform.DefaultPaths().InitScript
	netfilterHookPath = platform.DefaultPaths().NetfilterHook
	amnisEnvPath      = platform.DefaultPaths().EnvFile
	uninstallBinPaths = platform.DefaultPaths().UninstallBins()
	uninstallDataDirs = platform.DefaultPaths().UninstallDataDirs()
	uninstallLogGlobs = platform.DefaultPaths().UninstallLogGlobs()
	serviceRunner     = exec.Command
	installHook       = keenetic.InstallNDMHook
	removeHook        = keenetic.RemoveNDMHook
	flushKernelRules  = keenetic.FlushKernelRules
	cleanupFirewall   = func(ctx context.Context, l *logger.Logger) error { return netstack.NewFirewallManager(l).Cleanup(ctx) }
	newRCIClient      = func(l *logger.Logger) rci.KeeneticClient { return rci.NewClient(l) }
)

func runService(ctx context.Context, args []string, mgr *config.Manager, l *logger.Logger) error {
	if len(args) == 0 || isHelpFlag(args[0]) {
		renderLines(
			"Usage: amnis service <start|stop|restart|status|logs|pause|resume|uninstall>",
			"  logs [-q|--queries] [-r|--resources]   Inspect daemon, DNS query, or resource logs",
			"  uninstall [--full] [--yes]             Remove Amnis binaries and hooks (--full wipes configs)",
		)
		if len(args) == 0 {
			return errors.New("missing service action")
		}
		return nil
	}
	l.Info("service command requested", "op", "service", "command", args[0])

	switch args[0] {
	case "start", "restart":
		return execServiceAndWait(ctx, args[0])
	case "stop", "status":
		return execServiceCommand(args[0])
	case "logs":
		return renderServiceLogs(args[1:])
	case "pause":
		l.Info("pausing service", "op", "service")
		if err := atomicfs.WriteFile(amnisEnvPath, []byte("AMNIS_MODE=standalone\nAMNIS_STATE=paused\n"), 0o644); err != nil {
			return err
		}
		bridge, port, vpnIface := resolveHookParams(mgr)
		_ = installHook(ctx, keenetic.HookConfig{Bridge: bridge, Port: port, Mode: "paused", VPNIface: vpnIface})
		flushKernelRules(ctx, config.DefaultFwmarkHex, parseBridgeID(bridge), config.DefaultTableID, port)
		return execServiceAndWait(ctx, "restart")
	case "resume":
		l.Info("resuming service", "op", "service")
		if err := atomicfs.WriteFile(amnisEnvPath, []byte("AMNIS_MODE=standalone\nAMNIS_STATE=active\n"), 0o644); err != nil {
			return err
		}
		bridge, port, vpnIface := resolveHookParams(mgr)
		_ = installHook(ctx, keenetic.HookConfig{Bridge: bridge, Port: port, Mode: modeStandalone, VPNIface: vpnIface})
		return execServiceAndWait(ctx, "restart")
	case "uninstall":
		return runUninstall(ctx, args[1:], mgr, l)
	default:
		return fmt.Errorf("unknown service command: %s", args[0])
	}
}

func runUninstall(ctx context.Context, args []string, mgr *config.Manager, l *logger.Logger) error {
	fs := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	var full, yes bool
	fs.BoolVar(&full, "full", false, "Also wipe Amnis configs, VPN profiles, and logs")
	fs.BoolVar(&yes, "yes", false, "Skip interactive confirmation prompt")
	fs.BoolVar(&yes, "y", false, "Alias for --yes")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q (usage: amnis uninstall [--full] [--yes])", fs.Arg(0))
	}

	scope := "Stop Amnis and remove service, hooks, and binaries (configs preserved)"
	if full {
		scope = "PERMANENTLY remove Amnis, all configs, VPN profiles, and logs"
	}
	ok, err := confirmDestructive(scope+". Continue?", yes)
	if err != nil {
		return err
	}
	if !ok {
		renderLines("  " + tui.Gray("Uninstall cancelled."))
		return nil
	}
	if err := uninstallService(ctx, mgr, l, full); err != nil {
		return err
	}
	renderLines("  " + tui.BadgeOK("Amnis uninstalled cleanly."))
	return nil
}

func resolveHookParams(mgr *config.Manager) (bridge string, port int, vpnIface string) {
	if mgr == nil || mgr.Get() == nil {
		return "br0", config.DefaultListenPort, "awg0"
	}
	cfg := mgr.Get()
	bridge = keenetic.NormalizeBridgeName(cfg.Network.AnchorInterface)
	port = cfg.DNS.ListenPort
	if port <= 0 {
		port = config.DefaultListenPort
	}
	vpnIface = "awg0"
	if len(cfg.Connections) > 0 && strings.TrimSpace(cfg.Connections[0].Interface) != "" {
		vpnIface = strings.TrimSpace(cfg.Connections[0].Interface)
	}
	return bridge, port, vpnIface
}

func parseBridgeID(bridge string) int {
	n, err := strconv.Atoi(strings.TrimPrefix(keenetic.NormalizeBridgeName(bridge), "br"))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func execServiceCommand(action string) error {
	cmd := serviceRunner(serviceScriptPath, action)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// uninstallService performs a complete cleanup of Amnis runtime, kernel, and RCI state.
// When full=true, it additionally deletes all config files, VPN profiles, caches, and logs.
func uninstallService(ctx context.Context, mgr *config.Manager, l *logger.Logger, full bool) error {
	l.Info("uninstall requested", "op", "service", "full", full)
	bg := context.Background()

	_ = execServiceCommand("stop")

	client := newRCIClient(l)
	_, port, _ := resolveHookParams(mgr)
	report, auditErr := keenetic.RunAudit(ctx, client)
	if auditErr == nil {
		flushKernelRules(bg, config.DefaultFwmarkHex, report.SelectedBridgeID, config.DefaultTableID, port)
	} else {
		l.Warn("failed to audit bridge; attempting best-effort flush", slog.Any("error", auditErr))
		flushKernelRules(bg, config.DefaultFwmarkHex, 0, config.DefaultTableID, port)
		flushKernelRules(bg, config.DefaultFwmarkHex, 1, config.DefaultTableID, port)
	}

	if err := cleanupFirewall(bg, l); err != nil {
		l.Warn("firewall cleanup warning", slog.Any("error", err))
	}

	cleanupAmnisVPNInterfaces(bg, client, l)

	if auditErr == nil {
		var dnsSnapshot []string
		clearDoH := true
		if mgr != nil && mgr.Get() != nil {
			cfg := mgr.Get()
			dnsSnapshot = cfg.Network.BridgeDNSSnapshot
			clearDoH = cfg.DNS.LocalUpstream == ""
		}
		keenetic.DeprovisionServiceWithOptions(bg, client, report.SelectedBridge, dnsSnapshot, keenetic.DeprovisionOptions{
			ClearDoH:    clearDoH,
			RestoreIPv6: full,
		})
	}

	removeHook(bg)
	_ = os.Remove(netfilterHookPath)
	_ = execServiceCommand("stop")
	_ = os.Remove(serviceScriptPath)
	_ = os.Remove(amnisEnvPath)
	_ = os.Remove(resolvePIDFile())
	_ = os.Remove(platform.DefaultPaths().PIDFile)
	_ = os.Remove(platform.DefaultPaths().ReadyFile)

	for _, p := range uninstallBinPaths {
		_ = os.Remove(p)
	}

	if full {
		l.Warn("full uninstall: removing all Amnis data and logs", slog.String("op", "uninstall"))
		for _, dir := range uninstallDataDirs {
			_ = os.RemoveAll(dir)
		}
		for _, pattern := range uninstallLogGlobs {
			if matches, err := filepath.Glob(pattern); err == nil {
				for _, m := range matches {
					_ = os.Remove(m)
				}
			}
		}
	}

	l.Info("uninstall complete", "op", "uninstall", "full", full)
	return nil
}

func cleanupAmnisVPNInterfaces(ctx context.Context, client rci.KeeneticClient, l *logger.Logger) {
	ifaces, err := client.GetInterfaces(ctx)
	if err != nil {
		l.Warn("failed to list interfaces during VPN cleanup", slog.Any("error", err))
		return
	}
	deleted := 0
	for i := range ifaces {
		if keeneticvpn.IsAmnisOwned(&ifaces[i]) {
			if err := client.DeleteInterface(ctx, ifaces[i].ID); err != nil {
				l.Warn("failed to delete VPN interface", slog.String("iface", ifaces[i].ID), slog.Any("error", err))
				continue
			}
			deleted++
		}
	}
	if deleted > 0 {
		_ = client.Save(ctx)
		l.Info("removed Amnis VPN interfaces from NDM", slog.Int("count", deleted))
	}
}
