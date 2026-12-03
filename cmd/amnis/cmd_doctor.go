package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/diag"
	"github.com/AmnisProject/amnis/internal/platform/tui"
)

// runDoctor executes a 5-stage live end-to-end self-diagnostic on the router.
func runDoctor(ctx context.Context, cfg *config.AmnisConfig, args []string, out io.Writer) error {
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
	if asJSON {
		report := diag.RunDoctor(ctx, cfg, resolvePIDFile())
		if err := writeJSON(out, report); err != nil {
			return err
		}
		if !report.Healthy {
			return fmt.Errorf("doctor detected %d failing check(s)", report.Failures)
		}
		return nil
	}

	_, _ = fmt.Fprintln(out, tui.Banner("AMNIS DOCTOR", "5-Stage Self-Test · Daemon · AWG · PBR · DNS · Egress"))
	report := diag.RunDoctorStream(ctx, cfg, resolvePIDFile(), func(idx, total int, c diag.CheckResult) {
		renderDoctorCheck(out, idx, total, c)
	})
	_, _ = fmt.Fprintln(out)
	if report.Healthy {
		_, _ = fmt.Fprintf(out, "  %s\n\n", tui.BadgeOK("All core Amnis subsystems are healthy."))
		return nil
	}
	_, _ = fmt.Fprintf(out, "  %s\n", tui.BadgeErr(fmt.Sprintf("%d failing check(s) detected.", report.Failures)))
	renderDoctorHints(out, report.Checks)
	_, _ = fmt.Fprintln(out)
	return fmt.Errorf("doctor detected %d failing check(s)", report.Failures)
}

func renderDoctorCheck(out io.Writer, idx, total int, c diag.CheckResult) {
	var badge string
	switch c.Status {
	case diag.StatusOK:
		badge = tui.BadgeOK(c.Summary)
	case diag.StatusWarn:
		badge = tui.BadgeWarn(c.Summary)
	default:
		badge = tui.BadgeErr(c.Summary)
	}
	_, _ = fmt.Fprintf(out, "  [%d/%d] %-20s %s\n", idx, total, c.Name+":", badge)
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
			_, _ = fmt.Fprintf(out, "  %s %s\n", tui.Gray("Hint:"), hint)
		}
	}
}
