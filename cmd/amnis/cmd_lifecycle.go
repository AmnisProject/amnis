// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/AmnisProject/amnis/internal/cli"
	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/diag"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/platform/tui"
)

const (
	pathPIDFile    = "/var/run/amnis.pid"
	modeStandalone = config.DefaultDNSMode
)

func resolvePIDFile() string { return cli.ResolvePIDFile() }

func isProcessAlive(pidFile string) bool {
	_, alive := diag.IsProcessAlive(pidFile)
	return alive
}

func runStatus(cfg *config.AmnisConfig) {
	tui.RenderStatus(os.Stdout, cfg, tui.StatusOptions{
		PIDFile:  resolvePIDFile(),
		IsPaused: isServicePaused(),
	})
}

func runStatusCmd(ctx context.Context, cfg *config.AmnisConfig, args []string) error {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	var watch, asJSON bool
	fs.BoolVar(&watch, "watch", false, "Live refresh every 2 seconds")
	fs.BoolVar(&watch, "w", false, "Alias for --watch")
	fs.BoolVar(&asJSON, "json", false, "Output structured JSON snapshot")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if asJSON {
		snap := tui.BuildStatusSnapshot(cfg, tui.StatusOptions{
			PIDFile:  resolvePIDFile(),
			IsPaused: isServicePaused(),
		})
		return writeJSON(os.Stdout, snap)
	}
	if !watch {
		runStatus(cfg)
		return nil
	}

	watchCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		var buf bytes.Buffer
		tui.RenderStatus(&buf, cfg, tui.StatusOptions{
			PIDFile:  resolvePIDFile(),
			IsPaused: isServicePaused(),
		})
		_, _ = fmt.Fprintln(&buf, tui.Gray("  Press Ctrl+C to exit live watch mode (refreshing every 2s)..."))
		_, _ = fmt.Fprint(os.Stdout, tui.ClearScreen(), buf.String())
		select {
		case <-watchCtx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func renderServiceLogs(args []string) error {
	return cli.RenderServiceLogs(args)
}

const daemonReadyTimeout = 12 * time.Second

func restartIfDaemonRunning() {
	if isProcessAlive(resolvePIDFile()) {
		_ = os.Remove(platform.DefaultPaths().ReadyFile)
		if err := execServiceCommand("restart"); err == nil {
			_ = waitDaemonReady(context.Background(), daemonReadyTimeout)
		}
		return
	}
	if _, err := os.Stat(serviceScriptPath); err == nil {
		renderLines("  " + tui.BadgeWarn("Daemon is not running; start with 'amnis service start' to apply."))
	}
}

func restartOrStartDaemon() {
	if isProcessAlive(resolvePIDFile()) {
		_ = os.Remove(platform.DefaultPaths().ReadyFile)
		if err := execServiceCommand("restart"); err == nil {
			_ = waitDaemonReady(context.Background(), daemonReadyTimeout)
		}
		return
	}
	if _, err := os.Stat(serviceScriptPath); err != nil {
		return
	}
	if isServicePaused() {
		renderLines("  " + tui.BadgeWarn("Service is PAUSED; run 'amnis resume' to activate the new VPN profile."))
		return
	}
	_ = os.Remove(platform.DefaultPaths().ReadyFile)
	if err := execServiceCommand("start"); err != nil {
		renderLines("  " + tui.BadgeWarn("Saved config, but failed to start daemon: "+err.Error()))
		return
	}
	_ = waitDaemonReady(context.Background(), daemonReadyTimeout)
}
