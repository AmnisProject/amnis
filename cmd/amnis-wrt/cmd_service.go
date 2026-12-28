// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/cli"
	"github.com/AmnisProject/amnis/internal/core/diag"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/platform/atomicfs"
	"github.com/AmnisProject/amnis/internal/platform/termui"
	"github.com/AmnisProject/amnis/internal/platform/updater"
)

const daemonReadyTimeout = 12 * time.Second

var (
	pkgLookPath     = exec.LookPath
	pkgExec         = exec.CommandContext
	waitDaemonReady = updater.DefaultWaitDaemonReady
)

func unregisterOpenWrtPackage(ctx context.Context) {
	if opkg, err := pkgLookPath("opkg"); err == nil {
		if out, statusErr := pkgExec(ctx, opkg, "status", "amnis").Output(); statusErr == nil &&
			strings.Contains(string(out), "Status: install") {
			_ = pkgExec(ctx, opkg, "remove", "amnis").Run()
			return
		}
	}
	if apk, err := pkgLookPath("apk"); err == nil {
		if pkgExec(ctx, apk, "info", "-e", "amnis").Run() == nil {
			_ = pkgExec(ctx, apk, "del", "amnis").Run()
		}
	}
}

func isServicePaused() bool {
	data, err := os.ReadFile(platform.DefaultPaths().EnvFile)
	if err != nil {
		return false
	}
	return strings.Contains(string(data), "AMNIS_STATE=paused")
}

func writeServiceState(state string) error {
	envPath := platform.DefaultPaths().EnvFile
	if err := os.MkdirAll(filepath.Dir(envPath), 0o755); err != nil {
		return fmt.Errorf("service: mkdir %s: %w", filepath.Dir(envPath), err)
	}
	return atomicfs.WriteFile(envPath, []byte("AMNIS_STATE="+state+"\n"), 0o644)
}

func restartIfDaemonRunning(ctx context.Context, app *App) {
	procd := app.procdService()
	if !procd.IsInstalled() {
		return
	}
	if _, alive := diag.IsProcessAlive(cli.ResolvePIDFile()); !alive {
		if !isServicePaused() {
			_ = os.Remove(platform.DefaultPaths().ReadyFile)
			if err := procd.Action(ctx, "start"); err != nil {
				cli.RenderLines("  " + termui.BadgeWarn("Daemon is not running; start with 'amnis service start' to apply."))
				return
			}
			_ = waitDaemonReady(ctx, daemonReadyTimeout)
		} else {
			cli.RenderLines("  " + termui.BadgeWarn("Service is PAUSED; run 'amnis resume' to apply."))
		}
		return
	}
	_ = os.Remove(platform.DefaultPaths().ReadyFile)
	if err := procd.Restart(ctx); err == nil {
		_ = waitDaemonReady(ctx, daemonReadyTimeout)
	}
}

func runService(ctx context.Context, args []string, app *App) error {
	if len(args) == 0 || cli.IsHelpFlag(args[0]) {
		cli.RenderLines(
			"Usage: amnis service <start|stop|restart|reload|enable|disable|status|pause|resume>",
			"  Shortcuts: amnis stop | restart | pause | resume",
		)
		return nil
	}

	procd := app.procdService()
	action := strings.ToLower(strings.TrimSpace(args[0]))

	switch action {
	case "status":
		pid, alive := diag.IsProcessAlive(cli.ResolvePIDFile())
		state := "STOPPED"
		if alive {
			state = fmt.Sprintf("RUNNING (PID %d)", pid)
			if isServicePaused() {
				state += " [PAUSED]"
			}
		}
		cli.RenderLines(
			termui.KV("Service", state),
			termui.KV("Init Script", procd.InitPath()),
		)
		return nil

	case "pause":
		if err := writeServiceState("paused"); err != nil {
			return err
		}
		_ = app.dnsInterceptor().RemoveHook(ctx)
		restartIfDaemonRunning(ctx, app)
		cli.RenderLines("  " + termui.BadgeWarn("Amnis PAUSED — DNS DNAT removed, traffic flows directly via stock OpenWrt."))
		return nil

	case "resume":
		if err := writeServiceState("running"); err != nil {
			return err
		}
		restartIfDaemonRunning(ctx, app)
		cli.RenderLines("  " + termui.BadgeOK("Amnis RESUMED — policy routing and DNS snooping active."))
		return nil

	case "start", "stop", "restart", "reload", "enable", "disable":
		if !procd.IsInstalled() {
			if action == "stop" {
				_ = app.dnsInterceptor().RemoveHook(ctx)
				_ = app.netstack().Firewall().Cleanup(ctx)
				cli.RenderLines("  " + termui.BadgeOK("Cleaned up nftables table inet amnis (procd script not installed)."))
				return nil
			}
			return fmt.Errorf("procd init script %s not installed (run 'amnis setup' first)", procd.InitPath())
		}
		if action == "start" || action == "restart" {
			_ = os.Remove(platform.DefaultPaths().ReadyFile)
		}
		if err := procd.Action(ctx, action); err != nil {
			return err
		}
		if action == "start" || action == "restart" {
			_ = waitDaemonReady(ctx, daemonReadyTimeout)
		}
		if action == "stop" {
			_ = os.Remove(platform.DefaultPaths().ReadyFile)
			_ = app.dnsInterceptor().RemoveHook(ctx)
			_ = app.netstack().Firewall().Cleanup(ctx)
		}
		cli.RenderLines("  " + termui.BadgeOK("procd service "+action+" completed."))
		return nil

	default:
		return fmt.Errorf("unknown service action: %s", action)
	}
}

func runUninstall(ctx context.Context, args []string, app *App) error {
	fs := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	var full, yes bool
	fs.BoolVar(&full, "full", false, "Also wipe /etc/amnis configs, VPN profiles, cache, and logs")
	fs.BoolVar(&yes, "yes", false, "Skip interactive confirmation prompt")
	fs.BoolVar(&yes, "y", false, "Alias for --yes")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	ok, err := cli.ConfirmDestructive("Uninstall Amnis from OpenWrt?", yes)
	if err != nil {
		return err
	}
	if !ok {
		cli.RenderLines("  " + termui.BoldAmber("Uninstall cancelled."))
		return nil
	}

	procd := app.procdService()
	if procd.IsInstalled() {
		_ = procd.Stop(ctx)
		_ = procd.Remove(ctx)
	}
	_ = app.dnsInterceptor().RemoveHook(ctx)
	_ = app.netstack().Firewall().Cleanup(ctx)
	unregisterOpenWrtPackage(ctx)

	paths := platform.DefaultPaths()
	_ = os.Remove(paths.PIDFile)
	_ = os.Remove(paths.ReadyFile)
	for _, bin := range paths.UninstallBins() {
		_ = os.Remove(bin)
	}
	if full {
		for _, dir := range paths.UninstallDataDirs() {
			_ = os.RemoveAll(dir)
		}
		_ = os.RemoveAll(paths.CacheDir)
		for _, pattern := range paths.UninstallLogGlobs() {
			if matches, err := filepath.Glob(pattern); err == nil {
				for _, m := range matches {
					_ = os.Remove(m)
				}
			}
		}
	}
	cli.RenderLines("  " + termui.BadgeOK("Amnis uninstalled cleanly from OpenWrt."))
	return nil
}
