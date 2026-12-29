// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package openwrt

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
)

type nftS2SInbound struct {
	iface string
	cidr  string
}

// ApplySubnetRules atomically refreshes `amnis_s2s` (evaluated before RFC1918 LAN bypass)
// and, for rules with AllowInbound enabled, refreshes scoped inbound FORWARD rules in both
// `table inet amnis` and OpenWrt `fw4`.
func (m *NFTFirewallManager) ApplySubnetRules(ctx context.Context, rules []netstack.SubnetRule) error {
	var b strings.Builder
	m.mu.Lock()
	m.writeBootstrapLocked(&b)
	fmt.Fprintf(&b, "flush chain inet %s %s\n", m.table, chainS2S)
	stored := make([]netstack.SubnetRule, 0, len(rules))
	applied := 0
	for _, r := range rules {
		cidr, ok := normalizeIPv4Entry(r.CIDR)
		if !ok || r.Fwmark == 0 {
			continue
		}
		fmt.Fprintf(&b, "add rule inet %s %s ip daddr %s meta mark set meta mark & %s | 0x%x ct mark set ct mark & %s | 0x%x accept\n",
			m.table, chainS2S, cidr, markClear, r.Fwmark, markClear, r.Fwmark)
		r.CIDR = cidr
		stored = append(stored, r)
		applied++
	}
	hadPrevInbound := len(m.resolveS2SInboundLocked()) > 0
	hadPrevRouterIn := len(m.resolveS2SRouterInputLocked()) > 0
	m.s2sRules = stored
	inbound := m.resolveS2SInboundLocked()
	routerIn := m.resolveS2SRouterInputLocked()
	ifaces := make([]string, 0, len(m.masqIfaces))
	for k := range m.masqIfaces {
		ifaces = append(ifaces, k)
	}
	syncForward := len(ifaces) > 0 || len(inbound) > 0 || hadPrevInbound
	if syncForward {
		b.WriteString(m.buildForwardAndPostScriptLocked())
	}
	_, err := m.exec.RunStdin(ctx, b.String(), "nft", "-f", "-")
	if err == nil {
		if syncForward {
			m.syncFW4ForwardRules(ctx, ifaces)
		} else if len(routerIn) > 0 || hadPrevRouterIn {
			m.syncFW4InputRules(ctx)
		}
	}
	m.mu.Unlock()

	if err != nil {
		return fmt.Errorf("nftfw: apply s2s rules: %w", err)
	}
	if applied > 0 {
		m.log.Info("applied nftables site-to-site subnet rules",
			slog.String(logger.KeyOp, "firewall-apply"),
			slog.Int(logger.KeyCount, applied),
			slog.Int(logger.KeyRuleCount, len(inbound)))
	}
	return nil
}

func (m *NFTFirewallManager) resolveS2SInboundLocked() []nftS2SInbound {
	return m.resolveS2SEntriesLocked(func(r netstack.SubnetRule) bool { return r.AllowInbound })
}

func (m *NFTFirewallManager) resolveS2SRouterInputLocked() []nftS2SInbound {
	return m.resolveS2SEntriesLocked(func(r netstack.SubnetRule) bool { return r.AllowRouterInput })
}

func (m *NFTFirewallManager) resolveS2SEntriesLocked(pred func(netstack.SubnetRule) bool) []nftS2SInbound {
	if len(m.s2sRules) == 0 {
		return nil
	}
	tracked := make([]string, 0, len(m.masqIfaces))
	for iface := range m.masqIfaces {
		tracked = append(tracked, iface)
	}
	slices.Sort(tracked)
	var out []nftS2SInbound
	for _, r := range m.s2sRules {
		if !pred(r) || r.CIDR == "" {
			continue
		}
		if iface := strings.TrimSpace(r.Iface); isValidIfaceName(iface) {
			out = append(out, nftS2SInbound{iface: iface, cidr: r.CIDR})
			continue
		}
		for _, iface := range tracked {
			if isValidIfaceName(iface) {
				out = append(out, nftS2SInbound{iface: iface, cidr: r.CIDR})
			}
		}
	}
	return out
}

func (m *NFTFirewallManager) writeS2SInboundForwardLocked(b *strings.Builder) {
	anchor := strings.TrimSpace(m.anchorBridge)
	if !isValidIfaceName(anchor) {
		anchor = DefaultBridge
	}
	for _, in := range m.resolveS2SInboundLocked() {
		fmt.Fprintf(b, "add rule inet %s %s iifname %q ip saddr %s oifname %q accept\n",
			m.table, chainForward, in.iface, in.cidr, anchor)
	}
}

// ApplyDeviceRules atomically refreshes `amnis_devices` using native nftables `ether saddr`
// MAC matching (with IP fallback when MAC is absent).
func (m *NFTFirewallManager) ApplyDeviceRules(ctx context.Context, _ netstack.IPSetManager, rules []netstack.DeviceRule) (string, error) {
	var b strings.Builder
	m.mu.Lock()
	m.writeBootstrapLocked(&b)
	fmt.Fprintf(&b, "flush chain inet %s %s\n", m.table, chainDevices)

	// Pass 1: Direct Only rules take precedence and exit prerouting immediately.
	for _, r := range rules {
		if r.Mode != "direct" {
			continue
		}
		if match := deviceMatchExpr(r.MAC, r.IP); match != "" {
			fmt.Fprintf(&b, "add rule inet %s %s %s accept\n", m.table, chainDevices, match)
		}
	}
	// Pass 2: Full VPN rules mark unmarked packets with the device's target fwmark.
	for _, r := range rules {
		if r.Mode != "full_vpn" || r.Fwmark == 0 {
			continue
		}
		if match := deviceMatchExpr(r.MAC, r.IP); match != "" {
			fmt.Fprintf(&b, "add rule inet %s %s meta mark & %s == 0 %s meta mark set meta mark & %s | 0x%x\n",
				m.table, chainDevices, markMaskHex, match, markClear, r.Fwmark)
		}
	}
	m.mu.Unlock()

	if _, err := m.exec.RunStdin(ctx, b.String(), "nft", "-f", "-"); err != nil {
		return BackendNFTEther, fmt.Errorf("nftfw: apply device rules: %w", err)
	}
	if len(rules) > 0 {
		m.log.Info("applied nftables per-device policies",
			slog.String(logger.KeyOp, "firewall-devices"),
			slog.String(logger.KeyMode, BackendNFTEther),
			slog.Int(logger.KeyRuleCount, len(rules)))
	}
	return BackendNFTEther, nil
}

// SetBlockQUIC toggles UDP/443 rejection for VPN-marked flows in `amnis_quic`.
func (m *NFTFirewallManager) SetBlockQUIC(ctx context.Context, enabled bool) error {
	var b strings.Builder
	m.mu.Lock()
	m.blockQUIC = enabled
	m.writeBootstrapLocked(&b)
	fmt.Fprintf(&b, "flush chain inet %s %s\n", m.table, chainQUIC)
	if enabled {
		fmt.Fprintf(&b, "add rule inet %s %s udp dport 443 meta mark & %s != 0 reject with icmpx type port-unreachable\n",
			m.table, chainQUIC, markMaskHex)
	}
	m.mu.Unlock()

	if _, err := m.exec.RunStdin(ctx, b.String(), "nft", "-f", "-"); err != nil {
		return fmt.Errorf("nftfw: set block_quic=%v: %w", enabled, err)
	}
	return nil
}

func deviceMatchExpr(rawMAC, rawIP string) string {
	if normMAC, err := config.NormalizeMAC(rawMAC); err == nil && normMAC != "" {
		return "ether saddr " + strings.ToLower(normMAC)
	}
	if ip := net.ParseIP(strings.TrimSpace(rawIP)); ip != nil && ip.To4() != nil {
		return "ip saddr " + ip.To4().String()
	}
	return ""
}
