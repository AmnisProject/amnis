// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/AmnisProject/amnis/internal/cli"
	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/diag"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/core/telemetry"
	"github.com/AmnisProject/amnis/internal/platform/openwrt"
	"github.com/AmnisProject/amnis/internal/platform/termui"
)

type openwrtStatusReport struct {
	Platform  string                  `json:"platform"`
	Version   string                  `json:"version"`
	System    openwrt.SystemInfo      `json:"system"`
	DaemonPID int                     `json:"daemon_pid"`
	Running   bool                    `json:"running"`
	Paused    bool                    `json:"paused"`
	Tunnel    string                  `json:"tunnel_iface"`
	DNSAddr   string                  `json:"dns_addr"`
	Doctor    diag.DoctorReport       `json:"doctor"`
	IPSet     telemetry.IntelSnapshot `json:"ipset"`
}

func runStatus(ctx context.Context, args []string, app *App) error {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	var wantJSON, watch bool
	fs.BoolVar(&wantJSON, "json", false, "Output status report as JSON")
	fs.BoolVar(&watch, "watch", false, "Live refresh every 2 seconds")
	fs.BoolVar(&watch, "w", false, "Alias for --watch")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if !watch || wantJSON {
		return renderStatusOnce(ctx, app, wantJSON)
	}

	watchCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		termui.Writef(os.Stdout, "%s", termui.ClearScreen())
		if err := renderStatusOnce(watchCtx, app, false); err != nil {
			return err
		}
		cli.RenderLines(termui.Gray("  Press Ctrl+C to exit live watch mode (refreshing every 2s)..."))
		select {
		case <-watchCtx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func renderStatusOnce(ctx context.Context, app *App, wantJSON bool) error {
	cfg, _ := app.config()
	paths := platform.DefaultPaths()
	pidFile := cli.ResolvePIDFile()
	pid, running := diag.IsProcessAlive(pidFile)
	sysInfo := openwrt.DetectSystemInfo()
	doc := diag.RunDoctor(ctx, cfg, pidFile)

	var snap telemetry.Snapshot
	telemetry.NewNFTSetProvider(telemetry.DefaultExec, openwrt.NFTTableName, config.DefaultIPSetName).Provide(ctx, &snap)

	rep := openwrtStatusReport{
		Platform:  paths.Platform,
		Version:   version,
		System:    sysInfo,
		DaemonPID: pid,
		Running:   running,
		Paused:    isServicePaused(),
		Tunnel:    diag.DetectTunnelIface(cfg),
		DNSAddr:   fmt.Sprintf("127.0.0.1:%d", diag.ListenPort(cfg)),
		Doctor:    doc,
		IPSet:     snap.Intelligence,
	}
	if wantJSON {
		return cli.WriteJSON(os.Stdout, rep)
	}

	state := termui.BadgeErr("STOPPED")
	if running {
		state = termui.BadgeOK(fmt.Sprintf("RUNNING (PID %d)", pid))
		if rep.Paused {
			state = termui.BadgeWarn(fmt.Sprintf("PAUSED (PID %d)", pid))
		}
	}
	cli.RenderLines(
		"",
		termui.Banner("AMNIS OPENWRT STATUS", version+" · fw4/nftables"),
		termui.KV("Device", fmt.Sprintf("%s (%s)", sysInfo.Model, sysInfo.OSRelease)),
		termui.KV("Daemon", state),
		termui.KV("Bridge", cfg.Network.AnchorInterface),
		termui.KV("Tunnel", rep.Tunnel),
		termui.KV("DNS Proxy", rep.DNSAddr),
		termui.KV("NFT Set Entries", strconv.Itoa(rep.IPSet.IPSetCount)),
		termui.KV("Health", fmt.Sprintf("%d/%d checks OK", len(doc.Checks)-doc.Failures, len(doc.Checks))),
		"",
	)
	return nil
}

func runProbe(ctx context.Context, args []string, app *App) error {
	fs := flag.NewFlagSet("probe", flag.ContinueOnError)
	var traceDomain string
	var wantJSON bool
	fs.StringVar(&traceDomain, "trace", "", "Trace a domain through ULM, DNS proxy, and nftables set")
	fs.BoolVar(&wantJSON, "json", false, "Output probe result as JSON")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	if traceDomain != "" {
		cfg, _ := app.config()
		return cli.RunProbeTrace(ctx, cfg, traceDomain, wantJSON, app.astGuard(), app.netstack(), app.log)
	}

	info := openwrt.DetectSystemInfo()
	if wantJSON {
		return cli.WriteJSON(os.Stdout, info)
	}
	cli.RenderLines(
		termui.KV("Model", info.Model),
		termui.KV("OS Release", info.OSRelease),
		termui.KV("Target", info.Target),
		termui.KV("nftables (fw4)", strconv.FormatBool(info.HasNFT)),
		termui.KV("amneziawg-go", strconv.FormatBool(info.HasAWGGo)),
		termui.KV("kmod-amneziawg", strconv.FormatBool(info.HasKmodAWG)),
		termui.KV("Default Bridge", info.SelectedBridge),
	)
	return nil
}
