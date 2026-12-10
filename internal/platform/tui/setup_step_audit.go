// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package tui

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/platform/keenetic"
	"github.com/AmnisProject/amnis/internal/platform/rci"
)

func (w *SetupWizard) runInteractiveAudit() error {
	writeln(w.out, Section("[1/4]", "SYSTEM AUDIT & NETWORK SEGMENT"))
	writeln(w.out, Gray("  Inspecting KeeneticOS components, AmneziaWG 3.1 engine, and firewall rules..."))

	ctx, cancel := context.WithTimeout(w.ctx, 10*time.Second)
	defer cancel()

	var report *keenetic.AuditReport
	if w.client != nil {
		var err error
		if report, err = keenetic.RunAudit(ctx, w.client); err != nil {
			writef(w.out, "  %s %v\n", BadgeWarn("Audit warning:"), err)
		}
	}
	if report == nil {
		report = &keenetic.AuditReport{SelectedBridge: "Bridge0"}
	}
	w.state.AuditReport = report

	dohStr := map[bool]string{true: BadgeOK("Installed"), false: BadgeWarn("Missing (fallback to router DNS :53)")}[report.Components.HasDOH]
	writeln(w.out, KV("DNS-over-HTTPS", dohStr))

	if report.Components.AWGVersion != "" {
		awgStr := map[bool]string{true: BadgeOK(report.Components.AWGVersion), false: BadgeErr(report.Components.AWGVersion)}[report.Components.AWGReady]
		writeln(w.out, KV("AmneziaWG 3.1", awgStr))
	}

	fwStr := map[bool]string{false: BadgeOK("No conflicts detected"), true: BadgeWarn("KVAS DNS/PBR rules detected")}[report.Iptables.HasKvasConflict]
	writeln(w.out, KV("Firewall / KVAS", fwStr))

	if report.Iptables.HasKvasConflict {
		purge, err := w.promptYesNo("Remove KVAS now to prevent DNS/PBR conflicts?", true)
		if err != nil {
			return err
		}
		if purge {
			if err := keenetic.PurgeKVAS(w.ctx); err != nil {
				writef(w.out, "  %s %v\n", BadgeWarn("KVAS purge warning:"), err)
			} else {
				report.Iptables.HasKvasConflict, report.Iptables.HasKvasInstalled = false, false
				writeln(w.out, "  "+BadgeOK("KVAS removed and firewall chains cleaned."))
			}
		}
	}

	writeln(w.out)
	writeln(w.out, "  "+Bold("Select target LAN segment:"))
	writef(w.out, "    %s Main Home LAN (%s / br0) — protect main router network\n", BoldCyan("[1]"), report.SelectedBridge)
	writef(w.out, "    %s Dedicated Split Wi-Fi (auto-selected free Bridge) — separate VPN Wi-Fi with full main LAN access\n", BoldCyan("[2]"))

	choice, err := w.promptSegmentChoice()
	if err != nil {
		return err
	}
	if choice == "2" {
		ssid, pass, cidr, err := w.promptSplitWiFiParams()
		if err != nil {
			return err
		}
		report.SelectedBridge = "Bridge2"
		if w.client != nil {
			// Leave BridgeID empty so RCI selectFreeBridge automatically picks an unused segment.
			br, provErr := w.client.ProvisionSplitWiFiSegment(w.ctx, rci.SplitWiFiConfig{
				SSID: ssid, Password: pass, SubnetCIDR: cidr,
			})
			if provErr != nil {
				return fmt.Errorf("failed to provision Split Wi-Fi segment: %w", provErr)
			}
			if br != "" {
				report.SelectedBridge = br
			}
		}
		writef(w.out, "  %s Split Wi-Fi %s (SSID: %s, %s)\n", BadgeOK("Provisioned:"), report.SelectedBridge, ssid, cidr)
	} else {
		writef(w.out, "  %s Main Home LAN (%s)\n", BadgeOK("Selected:"), report.SelectedBridge)
	}
	return nil
}

func (w *SetupWizard) promptSegmentChoice() (string, error) {
	for {
		choice, err := w.promptDefault("Segment mode (1 or 2)", "1")
		if err != nil {
			return "", err
		}
		if c := strings.TrimSpace(choice); c == "1" || c == "2" {
			return c, nil
		}
		writeln(w.out, "  "+BadgeErr("Invalid choice: please enter '1' (Main Home LAN) or '2' (Split Wi-Fi)."))
	}
}

func (w *SetupWizard) promptSplitWiFiParams() (ssid, pass, cidr string, err error) {
	for {
		if ssid, err = w.promptDefault("Split Wi-Fi SSID", "Keenetic-Amnis"); err != nil || (len(ssid) >= 1 && len(ssid) <= 32) {
			break
		}
		writeln(w.out, "  "+BadgeErr("Invalid SSID: must be 1..32 characters."))
	}
	if err != nil {
		return "", "", "", err
	}
	for {
		if pass, err = w.promptDefault("Split Wi-Fi WPA2 Password (min 8 chars)", "amnis-vpn-2026"); err != nil || (len(pass) >= 8 && len(pass) <= 63) {
			break
		}
		writeln(w.out, "  "+BadgeErr("Invalid password: WPA2 requires 8..63 characters."))
	}
	if err != nil {
		return "", "", "", err
	}
	for {
		if cidr, err = w.promptDefault("Split Wi-Fi Subnet / Gateway CIDR", "192.168.22.1/24"); err != nil {
			return "", "", "", err
		}
		if ip, ipnet, parseErr := net.ParseCIDR(cidr); parseErr == nil && ip.To4() != nil && !ip.Equal(ipnet.IP) {
			break
		}
		writeln(w.out, "  "+BadgeErr("Invalid CIDR: expected gateway/mask like 192.168.22.1/24."))
	}
	return ssid, pass, cidr, nil
}
