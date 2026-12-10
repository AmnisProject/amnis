// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/diag"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/core/ulm"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
	"github.com/AmnisProject/amnis/internal/platform/termui"
)

// RunDoctor executes a 5-stage live end-to-end self-diagnostic on the router.
func RunDoctor(ctx context.Context, cfg *config.AmnisConfig, pidFile string, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	var asJSON bool
	fs.BoolVar(&asJSON, "json", false, "Output structured JSON report")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if out == nil {
		out = os.Stdout
	}
	if pidFile == "" {
		pidFile = ResolvePIDFile()
	}
	if asJSON {
		report := diag.RunDoctor(ctx, cfg, pidFile)
		if err := WriteJSON(out, report); err != nil {
			return err
		}
		if !report.Healthy {
			return fmt.Errorf("doctor detected %d failing check(s)", report.Failures)
		}
		return nil
	}

	termui.Writeln(out, termui.Banner("AMNIS DOCTOR", "5-Stage Self-Test · Daemon · AWG · PBR · DNS · Egress"))
	report := diag.RunDoctorStream(ctx, cfg, pidFile, func(idx, total int, c diag.CheckResult) {
		renderDoctorCheck(out, idx, total, c)
	})
	termui.Writeln(out)
	if report.Healthy {
		termui.Writef(out, "  %s\n\n", termui.BadgeOK("All core Amnis subsystems are healthy."))
		return nil
	}
	termui.Writef(out, "  %s\n", termui.BadgeErr(fmt.Sprintf("%d failing check(s) detected.", report.Failures)))
	renderDoctorHints(out, report.Checks)
	termui.Writeln(out)
	return fmt.Errorf("doctor detected %d failing check(s)", report.Failures)
}

func renderDoctorCheck(out io.Writer, idx, total int, c diag.CheckResult) {
	var badge string
	switch c.Status {
	case diag.StatusOK:
		badge = termui.BadgeOK(c.Summary)
	case diag.StatusWarn:
		badge = termui.BadgeWarn(c.Summary)
	default:
		badge = termui.BadgeErr(c.Summary)
	}
	termui.Writef(out, "  [%d/%d] %-20s %s\n", idx, total, c.Name+":", badge)
}

func renderDoctorHints(out io.Writer, checks []diag.CheckResult) {
	hints := map[string]string{
		"daemon": "Start the daemon with 'amnis service start' or inspect 'amnis logs'.",
		"tunnel": "Verify active profile with 'amnis vpn list' and check handshake in 'amnis status'.",
		"pbr":    "Re-apply routing rules via 'amnis restart' or check 'amnis service logs'.",
		"dns":    "Verify DNS upstreams with 'amnis dns list' and run 'amnis probe --trace chatgpt.com'.",
	}
	for _, c := range checks {
		if c.Status != diag.StatusError {
			continue
		}
		if hint, ok := hints[c.ID]; ok {
			termui.Writef(out, "  %s %s\n", termui.Gray("Hint:"), hint)
		}
	}
}

// RunCollect builds a redacted diagnostic .tar.gz archive for troubleshooting.
func RunCollect(ctx context.Context, l *logger.Logger, args ...string) error {
	fs := flag.NewFlagSet("collect", flag.ContinueOnError)
	outputFile := platform.DefaultPaths().DiagArchiveFile
	fs.StringVar(&outputFile, "output", outputFile, "Diagnostic archive output path")
	fs.StringVar(&outputFile, "o", outputFile, "Alias for --output")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	l.Info("starting diagnostic collection",
		slog.String(logger.KeyOp, logger.OpCollect),
		slog.String(logger.KeyCollectArchive, outputFile))

	if err := os.MkdirAll(filepath.Dir(outputFile), 0o755); err != nil {
		return fmt.Errorf("failed to create directory: %w", err)
	}
	f, err := os.Create(outputFile)
	if err != nil {
		return fmt.Errorf("failed to create archive: %w", err)
	}
	if err := diag.WriteSanitizedArchive(ctx, f, l); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("collect: close archive: %w", err)
	}

	sizeKB := ""
	if st, stErr := os.Stat(outputFile); stErr == nil {
		sizeKB = fmt.Sprintf(" (%.1f KB)", float64(st.Size())/1024.0)
	}
	RenderLines(
		"  "+termui.BadgeOK("Sanitized diagnostic bundle saved: "+termui.Bold(outputFile)+termui.Gray(sizeKB)),
		"  "+termui.Gray("Private keys, preshared keys, and WebUI password hashes were automatically stripped."),
	)
	l.Info("diagnostic collection finished successfully",
		slog.String(logger.KeyOp, logger.OpCollect),
		slog.String(logger.KeyCollectArchive, outputFile))
	return nil
}

// RunProbeTrace traces a domain through ULM matching, local DNS micro-proxy, and kernel IPSet/nft set.
func RunProbeTrace(
	ctx context.Context,
	cfg *config.AmnisConfig,
	domain string,
	wantJSON bool,
	fetcher ulm.StreamFetcher,
	netMgr netstack.Manager,
	l *logger.Logger,
) error {
	coord := NewULMCoordinator(cfg, fetcher, l)
	_ = coord.Boot(ctx, func() ulm.Engine { return ulm.NewRadixEngine(l.Logger) })
	matchFn := func(d string) (ulm.RouteID, bool) {
		rid, _, matched := coord.MatchDomainSource(d)
		return rid, matched
	}
	var listFn func(context.Context, string) ([]string, error)
	if netMgr != nil {
		listFn = netMgr.IPSet().List
	}
	res := diag.TraceDomain(ctx, cfg, domain, matchFn, listFn)
	if wantJSON {
		return WriteJSON(os.Stdout, res)
	}
	RenderLines(
		termui.KV("Domain", termui.Bold(res.Domain)),
		termui.KV("ULM Action", res.ULMAction),
		termui.KV("DNS Proxy", res.DNSAddr),
		termui.KV("Resolved IPs", fmt.Sprintf("%v", res.ResolvedIPs)),
		termui.KV("Kernel Set Hits", fmt.Sprintf("%v", res.IPSetHits)),
	)
	if res.DNSError != "" {
		RenderLines(termui.KV("DNS Error", termui.BadgeErr(res.DNSError)))
	}
	return nil
}
