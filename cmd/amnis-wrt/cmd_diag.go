package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"

	"github.com/AmnisProject/amnis/internal/core/diag"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/core/telemetry"
	"github.com/AmnisProject/amnis/internal/core/ulm"
	"github.com/AmnisProject/amnis/internal/platform/openwrt"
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
	var wantJSON bool
	fs.BoolVar(&wantJSON, "json", false, "Output status report as JSON")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	cfg, _ := app.config()
	paths := platform.DefaultPaths()
	pid, running := diag.IsProcessAlive(paths.PIDFile)
	sysInfo := openwrt.DetectSystemInfo()
	doc := diag.RunDoctor(ctx, cfg, paths.PIDFile)

	var snap telemetry.Snapshot
	telemetry.NewIPSetProvider(telemetry.DefaultExec, "amnis_unlock").Provide(ctx, &snap)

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
		return writeJSON(os.Stdout, rep)
	}

	state := badgeErr("STOPPED")
	if running {
		state = badgeOK(fmt.Sprintf("RUNNING (PID %d)", pid))
		if rep.Paused {
			state = badgeWarn(fmt.Sprintf("PAUSED (PID %d)", pid))
		}
	}
	renderLines(
		"",
		"  "+boldCyan("AMNIS OPENWRT STATUS")+" "+dimGray("("+version+" · fw4/nftables)"),
		kvLine("Device", fmt.Sprintf("%s (%s)", sysInfo.Model, sysInfo.OSRelease)),
		kvLine("Daemon", state),
		kvLine("Bridge", cfg.Network.AnchorInterface),
		kvLine("Tunnel", rep.Tunnel),
		kvLine("DNS Proxy", rep.DNSAddr),
		kvLine("NFT Set Entries", strconv.Itoa(rep.IPSet.IPSetCount)),
		kvLine("Health", fmt.Sprintf("%d/%d checks OK", len(doc.Checks)-doc.Failures, len(doc.Checks))),
		"",
	)
	return nil
}

func runDoctor(ctx context.Context, args []string, app *App) error {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	var wantJSON bool
	fs.BoolVar(&wantJSON, "json", false, "Output doctor report as JSON")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	cfg, _ := app.config()
	pidFile := platform.DefaultPaths().PIDFile
	if wantJSON {
		rep := diag.RunDoctor(ctx, cfg, pidFile)
		if err := writeJSON(os.Stdout, rep); err != nil {
			return err
		}
		if !rep.Healthy {
			return fmt.Errorf("doctor detected %d failing check(s)", rep.Failures)
		}
		return nil
	}

	renderLines("", "  "+boldCyan("AMNIS OPENWRT DOCTOR")+" "+dimGray("(5-stage self-diagnostics)"))
	rep := diag.RunDoctorStream(ctx, cfg, pidFile, func(idx, total int, res diag.CheckResult) {
		badge := badgeOK(res.Summary)
		switch res.Status {
		case diag.StatusWarn:
			badge = badgeWarn(res.Summary)
		case diag.StatusError:
			badge = badgeErr(res.Summary)
		}
		renderLines(fmt.Sprintf("  [%d/%d] %-22s %s", idx, total, res.Name, badge))
	})
	renderLines("")
	if !rep.Healthy {
		return fmt.Errorf("doctor detected %d failing check(s)", rep.Failures)
	}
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
		coord := newULMCoordinator(cfg, app.astGuard(), app.log)
		_ = coord.Boot(ctx, func() ulm.Engine { return ulm.NewRadixEngine(app.log.Logger) })
		matchFn := func(domain string) (ulm.RouteID, bool) {
			rid, _, matched := coord.MatchDomainSource(domain)
			return rid, matched
		}
		res := diag.TraceDomain(ctx, cfg, traceDomain, matchFn, app.netstack().IPSet().List)
		if wantJSON {
			return writeJSON(os.Stdout, res)
		}
		renderLines(
			kvLine("Domain", res.Domain),
			kvLine("ULM Action", res.ULMAction),
			kvLine("DNS Proxy", res.DNSAddr),
			kvLine("Resolved IPs", fmt.Sprintf("%v", res.ResolvedIPs)),
			kvLine("NFT Set Hits", fmt.Sprintf("%v", res.IPSetHits)),
		)
		if res.DNSError != "" {
			renderLines(kvLine("DNS Error", badgeErr(res.DNSError)))
		}
		return nil
	}

	info := openwrt.DetectSystemInfo()
	if wantJSON {
		return writeJSON(os.Stdout, info)
	}
	renderLines(
		kvLine("Model", info.Model),
		kvLine("OS Release", info.OSRelease),
		kvLine("Target", info.Target),
		kvLine("nftables (fw4)", strconv.FormatBool(info.HasNFT)),
		kvLine("amneziawg-go", strconv.FormatBool(info.HasAWGGo)),
		kvLine("kmod-amneziawg", strconv.FormatBool(info.HasKmodAWG)),
		kvLine("Default Bridge", info.SelectedBridge),
	)
	return nil
}

func runCollect(ctx context.Context, args []string, app *App) error {
	fs := flag.NewFlagSet("collect", flag.ContinueOnError)
	var outPath string
	fs.StringVar(&outPath, "o", platform.DefaultPaths().DiagArchiveFile, "Output path for sanitized .tar.gz bundle")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	f, err := os.Create(outPath)
	if err != nil {
		return fmt.Errorf("collect: create %s: %w", outPath, err)
	}
	if err := diag.WriteSanitizedArchive(ctx, f, app.log); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("collect: close %s: %w", outPath, err)
	}
	info, _ := os.Stat(outPath)
	sizeKB := float64(0)
	if info != nil {
		sizeKB = float64(info.Size()) / 1024.0
	}
	renderLines("  " + badgeOK(fmt.Sprintf("Sanitized diagnostic bundle saved: %s (%.1f KB)", outPath, sizeKB)))
	return nil
}
