// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package openwrt

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/AmnisProject/amnis/internal/platform/atomicfs"
)

const (
	fw4ForwardIncludePath  = "/usr/share/nftables.d/chain-pre/forward/100-amnis-vpn.nft"
	fw4InputIncludePath    = "/usr/share/nftables.d/chain-pre/input/100-amnis-vpn-input.nft"
	fw4VPNRuleComment      = "amnis-vpn"
	fw4VPNInputRuleComment = "amnis-vpn-in"
)

// syncFW4ForwardRules keeps OpenWrt's `table inet fw4` forward chain aligned with Amnis VPN
// interfaces so:
//  1. `fw4` forward policy `drop` accepts LAN <-> VPN traffic.
//  2. VPN flows are accepted BEFORE `fw4`'s `flow add @ft` rule, preserving PBR/ct mark when
//     software/hardware flow offloading is enabled while leaving Direct WAN offloaded.
//  3. `/usr/share/nftables.d/chain-pre/forward/100-amnis-vpn.nft` persists across `fw4 reload`.
func (m *NFTFirewallManager) syncFW4ForwardRules(ctx context.Context, ifaces []string) {
	sorted := append([]string(nil), ifaces...)
	sort.Strings(sorted)
	inbound := m.resolveS2SInboundLocked()
	anchor := strings.TrimSpace(m.anchorBridge)
	if !isValidIfaceName(anchor) {
		anchor = DefaultBridge
	}

	if m.fw4IncludePath != "" {
		if len(sorted) == 0 && len(inbound) == 0 {
			_ = os.Remove(m.fw4IncludePath)
		} else {
			var inc strings.Builder
			inc.WriteString("# Managed by Amnis: permit VPN forwarding and bypass fw4 flowtable offload for VPN tunnels.\n")
			for _, iface := range sorted {
				fmt.Fprintf(&inc, "oifname %q accept comment %q\n", iface, fw4VPNRuleComment)
				fmt.Fprintf(&inc, "iifname %q ct state established,related accept comment %q\n", iface, fw4VPNRuleComment)
			}
			for _, in := range inbound {
				fmt.Fprintf(&inc, "iifname %q ip saddr %s oifname %q accept comment %q\n", in.iface, in.cidr, anchor, fw4VPNRuleComment)
			}
			if err := os.MkdirAll(filepath.Dir(m.fw4IncludePath), 0o755); err == nil {
				_ = atomicfs.WriteFile(m.fw4IncludePath, []byte(inc.String()), 0o644)
			}
		}
	}

	// Live update `table inet fw4 chain forward` if fw4 is active on this host.
	out, err := m.exec.Run(ctx, "nft", "-a", "list", "chain", "inet", "fw4", "forward")
	if err != nil {
		return
	}

	var script strings.Builder
	for _, h := range extractCommentHandles(string(out), fw4VPNRuleComment) {
		fmt.Fprintf(&script, "delete rule inet fw4 forward handle %s\n", h)
	}
	for _, in := range inbound {
		fmt.Fprintf(&script, "insert rule inet fw4 forward iifname %q ip saddr %s oifname %q accept comment %q\n", in.iface, in.cidr, anchor, fw4VPNRuleComment)
	}
	for _, iface := range sorted {
		fmt.Fprintf(&script, "insert rule inet fw4 forward iifname %q ct state established,related accept comment %q\n", iface, fw4VPNRuleComment)
		fmt.Fprintf(&script, "insert rule inet fw4 forward oifname %q accept comment %q\n", iface, fw4VPNRuleComment)
	}
	if script.Len() > 0 {
		_, _ = m.exec.RunStdin(ctx, script.String(), "nft", "-f", "-")
	}
	m.syncFW4InputRules(ctx)
}

// syncFW4InputRules manages opt-in S2S router INPUT rules in `table inet fw4 chain input`
// and persists them via `/usr/share/nftables.d/chain-pre/input/100-amnis-vpn-input.nft`.
func (m *NFTFirewallManager) syncFW4InputRules(ctx context.Context) {
	routerIn := m.resolveS2SRouterInputLocked()

	if m.fw4InputIncludePath != "" {
		if len(routerIn) == 0 {
			_ = os.Remove(m.fw4InputIncludePath)
		} else {
			var inc strings.Builder
			inc.WriteString("# Managed by Amnis: opt-in S2S router INPUT access (WebUI/SSH/DNS).\n")
			for _, in := range routerIn {
				fmt.Fprintf(&inc, "iifname %q ip saddr %s accept comment %q\n", in.iface, in.cidr, fw4VPNInputRuleComment)
			}
			if err := os.MkdirAll(filepath.Dir(m.fw4InputIncludePath), 0o755); err == nil {
				_ = atomicfs.WriteFile(m.fw4InputIncludePath, []byte(inc.String()), 0o644)
			}
		}
	}

	out, err := m.exec.Run(ctx, "nft", "-a", "list", "chain", "inet", "fw4", "input")
	if err != nil {
		return
	}

	var script strings.Builder
	for _, h := range extractCommentHandles(string(out), fw4VPNInputRuleComment) {
		fmt.Fprintf(&script, "delete rule inet fw4 input handle %s\n", h)
	}
	for _, in := range routerIn {
		fmt.Fprintf(&script, "insert rule inet fw4 input iifname %q ip saddr %s accept comment %q\n", in.iface, in.cidr, fw4VPNInputRuleComment)
	}
	if script.Len() > 0 {
		_, _ = m.exec.RunStdin(ctx, script.String(), "nft", "-f", "-")
	}
}

func extractCommentHandles(raw, comment string) []string {
	marker := fmt.Sprintf("comment %q", comment)
	var handles []string
	for line := range strings.SplitSeq(raw, "\n") {
		if !strings.Contains(line, marker) {
			continue
		}
		_, after, ok := strings.Cut(line, "# handle ")
		if !ok {
			continue
		}
		h := strings.TrimSpace(after)
		if h != "" {
			handles = append(handles, h)
		}
	}
	return handles
}
