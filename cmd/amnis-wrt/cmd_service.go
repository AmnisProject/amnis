package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/diag"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/platform/atomicfs"
)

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
	if _, alive := diag.IsProcessAlive(platform.DefaultPaths().PIDFile); !alive {
		return
	}
	_ = procd.Restart(ctx)
}

func runService(ctx context.Context, args []string, app *App) error {
	if len(args) == 0 || isHelpFlag(args[0]) {
		renderLines(
			"Usage: amnis service <start|stop|restart|reload|enable|disable|status|pause|resume>",
			"  Shortcuts: amnis stop | restart | pause | resume",
		)
		return nil
	}

	procd := app.procdService()
	action := strings.ToLower(strings.TrimSpace(args[0]))

	switch action {
	case "status":
		pid, alive := diag.IsProcessAlive(platform.DefaultPaths().PIDFile)
		state := "STOPPED"
		if alive {
			state = fmt.Sprintf("RUNNING (PID %d)", pid)
			if isServicePaused() {
				state += " [PAUSED]"
			}
		}
		renderLines(
			kvLine("Service", state),
			kvLine("Init Script", procd.InitPath()),
		)
		return nil

	case "pause":
		if err := writeServiceState("paused"); err != nil {
			return err
		}
		_ = app.dnsInterceptor().RemoveHook(ctx)
		restartIfDaemonRunning(ctx, app)
		renderLines("  " + badgeWarn("Amnis PAUSED — DNS DNAT removed, traffic flows directly via stock OpenWrt."))
		return nil

	case "resume":
		if err := writeServiceState("running"); err != nil {
			return err
		}
		restartIfDaemonRunning(ctx, app)
		renderLines("  " + badgeOK("Amnis RESUMED — policy routing and DNS snooping active."))
		return nil

	case "start", "stop", "restart", "reload", "enable", "disable":
		if !procd.IsInstalled() {
			if action == "stop" {
				_ = app.dnsInterceptor().RemoveHook(ctx)
				_ = app.netstack().Firewall().Cleanup(ctx)
				renderLines("  " + badgeOK("Cleaned up nftables table inet amnis (procd script not installed)."))
				return nil
			}
			return fmt.Errorf("procd init script %s not installed (run 'amnis setup' first)", procd.InitPath())
		}
		if err := procd.Action(ctx, action); err != nil {
			return err
		}
		if action == "stop" {
			_ = app.dnsInterceptor().RemoveHook(ctx)
			_ = app.netstack().Firewall().Cleanup(ctx)
		}
		renderLines("  " + badgeOK("procd service "+action+" completed."))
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

	if !yes {
		_, _ = fmt.Fprint(os.Stdout, "  Uninstall Amnis from OpenWrt? [y/N]: ")
		ans, err := readLineUnbuffered(os.Stdin)
		if err != nil || !strings.EqualFold(strings.TrimSpace(ans), "y") {
			renderLines("  " + boldAmber("Uninstall cancelled."))
			return nil
		}
	}

	procd := app.procdService()
	if procd.IsInstalled() {
		_ = procd.Stop(ctx)
		_ = procd.Remove(ctx)
	}
	_ = app.dnsInterceptor().RemoveHook(ctx)
	_ = app.netstack().Firewall().Cleanup(ctx)

	paths := platform.DefaultPaths()
	_ = os.Remove(paths.PIDFile)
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
	renderLines("  " + badgeOK("Amnis uninstalled cleanly from OpenWrt."))
	return nil
}

func renderServiceLogs(args []string) error {
	fs := flag.NewFlagSet("logs", flag.ContinueOnError)
	var queries bool
	var lines int
	fs.BoolVar(&queries, "queries", false, "Show DNS snooping query log")
	fs.BoolVar(&queries, "q", false, "Alias for --queries")
	fs.IntVar(&lines, "n", 60, "Number of trailing log lines to display")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	path := platform.DefaultPaths().LogFile
	if queries {
		path = platform.DefaultPaths().QueryLogFile
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("logs: read %s: %w", path, err)
	}
	all := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	if lines > 0 && len(all) > lines {
		all = all[len(all)-lines:]
	}
	renderLines(all...)
	return nil
}
