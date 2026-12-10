// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package keenetic provides KeeneticOS-specific platform orchestration:
// system audit, NDM netfilter hook generation, DNS/IPv6 RCI provisioning,
// kernel rule cleanup, and streaming binary inspection.
package keenetic

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/rci"
)

// MaxBridgeID is the highest Keenetic LAN bridge index scanned during audit.
const MaxBridgeID = 9

// PolicyAmnis is the optional NDM policy name checked during audit.
const PolicyAmnis = "Amnis"

// AuditReport summarizes KeeneticOS environment readiness and KVAS conflicts.
type AuditReport struct {
	Timestamp        time.Time      `json:"timestamp"`
	SelectedBridge   string         `json:"selected_bridge"`
	SelectedBridgeID int            `json:"selected_bridge_id"`
	Components       ComponentAudit `json:"components"`
	Iptables         IptablesAudit  `json:"iptables"`
}

// ComponentAudit captures installed KeeneticOS DNS and AmneziaWG 3.1+ capabilities.
type ComponentAudit struct {
	HasDOH     bool   `json:"has_doh"`
	HasDOT     bool   `json:"has_dot"`
	OSRelease  string `json:"os_release"`
	AWGMode    string `json:"awg_mode"`    // "native-3.1" | "userspace-3.1" | "legacy" | "missing"
	AWGVersion string `json:"awg_version"` // Human-readable summary
	AWGReady   bool   `json:"awg_ready"`
}

// IptablesAudit reports existing DNS redirect or KVAS conflicts.
type IptablesAudit struct {
	HasKvasInstalled bool     `json:"has_kvas_installed"`
	HasKvasConflict  bool     `json:"has_kvas_conflict"`
	ExistingRules    []string `json:"existing_rules"`
}

var execCommand = exec.CommandContext

// RunAudit performs a read-only KeeneticOS system inspection before setup/start.
func RunAudit(ctx context.Context, client rci.KeeneticClient) (*AuditReport, error) {
	l := logger.FromContext(ctx).WithComponent("keenetic-audit")
	l.Info("starting KeeneticOS environment audit", slog.String(logger.KeyOp, logger.OpProbe))

	report := &AuditReport{Timestamp: time.Now()}

	if err := auditComponents(ctx, client, report, l); err != nil {
		return nil, fmt.Errorf("keenetic: audit components: %w", err)
	}
	if err := findBestBridge(ctx, report, l); err != nil {
		return nil, err
	}
	if err := auditFirewall(ctx, report, l); err != nil {
		return nil, fmt.Errorf("keenetic: audit firewall: %w", err)
	}

	l.Info("audit complete", slog.String(logger.KeyIface, report.SelectedBridge))
	return report, nil
}

func auditComponents(ctx context.Context, client rci.KeeneticClient, report *AuditReport, l *logger.Logger) error {
	ver, err := client.GetVersion(ctx)
	if err != nil {
		return err
	}

	raw := ver.NDW.Components + "," + ver.NDW.Features
	if strings.Contains(raw, "dns-https") {
		report.Components.HasDOH = true
		l.Debug("keenetic component found", slog.String(logger.KeyName, "dns-https"))
	}
	if strings.Contains(raw, "dns-tls") {
		report.Components.HasDOT = true
		l.Debug("keenetic component found", slog.String(logger.KeyName, "dns-tls"))
	}

	osLabel := strings.TrimSpace(ver.Title)
	if osLabel == "" {
		osLabel = strings.TrimSpace(ver.Release)
	}
	report.Components.OSRelease = osLabel

	if IsNativeAWG31Supported(ver.Release, ver.Title) {
		report.Components.AWGMode = "native-3.1"
		report.Components.AWGVersion = "KeeneticOS " + osLabel + " (Native AWG 3.1 Mode A)"
		report.Components.AWGReady = true
	} else {
		mode, summary, ready := ProbeUserspaceAWG31("/opt/bin/amneziawg-go")
		report.Components.AWGMode = mode
		report.Components.AWGVersion = summary
		report.Components.AWGReady = ready
	}
	return nil
}

func findBestBridge(ctx context.Context, report *AuditReport, l *logger.Logger) error {
	for i := 0; i <= MaxBridgeID; i++ {
		name := fmt.Sprintf("Bridge%d", i)
		iface := fmt.Sprintf("br%d", i)

		cmd := execCommand(ctx, "ip", "addr", "show", iface)
		var out bytes.Buffer
		cmd.Stdout = &out
		if err := cmd.Run(); err != nil {
			continue
		}
		if strings.Contains(out.String(), "inet ") {
			report.SelectedBridge = name
			report.SelectedBridgeID = i
			l.Info("selected active LAN bridge", slog.String(logger.KeyIface, name))
			return nil
		}
	}
	return errors.New("could not find an active Bridge interface (br0..br9)")
}

func auditFirewall(ctx context.Context, report *AuditReport, l *logger.Logger) error {
	for _, p := range []string{"/opt/apps/kvas", "/opt/bin/kvas", "/opt/sbin/kvas", "/opt/etc/init.d/S07kvas"} {
		if _, err := os.Stat(p); err == nil {
			report.Iptables.HasKvasInstalled = true
			report.Iptables.HasKvasConflict = true
			break
		}
	}

	cmd := execCommand(ctx, "iptables-save", "-t", "nat")
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return err
	}

	for _, line := range strings.Split(stdout.String(), "\n") {
		if strings.Contains(line, "KVAS") {
			report.Iptables.HasKvasInstalled = true
			report.Iptables.HasKvasConflict = true
		}
		// Ignore Amnis's own DNS interception DNAT rules when re-running setup on a live daemon.
		if isOwnAmnisDNSRule(line) {
			continue
		}
		if strings.Contains(line, "KVAS_DNS") ||
			((strings.Contains(line, "REDIRECT") || strings.Contains(line, "DNAT")) && strings.Contains(line, "53")) {
			report.Iptables.HasKvasConflict = true
			report.Iptables.ExistingRules = append(report.Iptables.ExistingRules, line)
			l.Warn("found existing DNS redirect conflict",
				slog.String(logger.KeyOp, logger.OpProbe),
				slog.String(logger.KeyReason, strings.TrimSpace(line)))
		}
	}
	return nil
}

func isOwnAmnisDNSRule(line string) bool {
	if strings.Contains(line, "AMNIS_") {
		return true
	}
	return strings.Contains(line, "--to-destination 127.0.0.1:9753")
}
