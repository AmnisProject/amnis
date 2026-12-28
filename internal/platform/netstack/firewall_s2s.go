// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package netstack

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"strings"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

const (
	s2sChain   = "AMNIS_S2S"
	s2sInChain = "AMNIS_S2S_IN"
)

type s2sInboundEntry struct {
	iface string
	cidr  string
}

// ApplySubnetRules installs explicit site-to-site IPv4 CIDR mangle marks in AMNIS_S2S
// inserted at position 1 of AMNIS_MANGLE (ahead of RFC1918 LAN RETURN rules), and when
// AllowInbound is set, installs strictly scoped inbound FORWARD rules in AMNIS_S2S_IN
// (linked from AMNIS_FORWARD ahead of KeeneticOS public drop chains).
// When rules is empty, both AMNIS_S2S and AMNIS_S2S_IN are cleanly removed.
func (m *iptablesManager) ApplySubnetRules(ctx context.Context, rules []SubnetRule) error {
	if len(rules) == 0 {
		m.cleanupSubnets(ctx)
		return nil
	}
	return m.retryOnChainFlush(ctx, "firewall-s2s", func() error {
		return m.applySubnetRulesOnce(ctx, rules)
	})
}

func (m *iptablesManager) applySubnetRulesOnce(ctx context.Context, rules []SubnetRule) error {
	_ = m.run(ctx, "-t", tableMangle, "-N", amnisChain)
	_ = m.run(ctx, "-t", tableMangle, "-N", s2sChain)
	_ = m.run(ctx, "-t", tableMangle, "-F", s2sChain)

	m.mu.Lock()
	anchor := m.anchorBridge
	trackedIfaces := append([]string(nil), m.masqIfaces...)
	m.mu.Unlock()
	if anchor == "" {
		anchor = mainBridge
	}

	applied := 0
	inbound := make([]s2sInboundEntry, 0, len(rules))
	for _, r := range rules {
		cidr := strings.TrimSpace(r.CIDR)
		if cidr == "" || r.Fwmark == 0 {
			continue
		}
		ip, ipNet, err := net.ParseCIDR(cidr)
		if err != nil || ip.To4() == nil {
			return fmt.Errorf("firewall: invalid s2s IPv4 CIDR %q", cidr)
		}
		cidr = ipNet.String()
		markMask := fmt.Sprintf("0x%x/%s", r.Fwmark, markMaskHex)
		if err := m.run(ctx, "-t", tableMangle, "-A", s2sChain, "-d", cidr, "-j", "MARK", "--set-xmark", markMask); err != nil {
			return fmt.Errorf("firewall: s2s mark %s: %w", cidr, err)
		}
		if err := m.run(ctx, "-t", tableMangle, "-A", s2sChain, "-d", cidr, "-j", "CONNMARK", "--save-mark", "--nfmask", markMaskHex, "--ctmask", markMaskHex); err != nil {
			return fmt.Errorf("firewall: s2s connmark %s: %w", cidr, err)
		}
		if err := m.run(ctx, "-t", tableMangle, "-A", s2sChain, "-d", cidr, "-j", "RETURN"); err != nil {
			return fmt.Errorf("firewall: s2s return %s: %w", cidr, err)
		}
		if r.AllowInbound {
			ifaces := resolveS2SInboundIfaces(r.Iface, trackedIfaces)
			for _, iface := range ifaces {
				inbound = append(inbound, s2sInboundEntry{iface: iface, cidr: cidr})
			}
		}
		applied++
	}

	if applied == 0 {
		m.cleanupSubnets(ctx)
		return nil
	}

	// Ensure AMNIS_S2S runs at rule #1 in AMNIS_MANGLE before 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16 RETURN.
	if _, err := m.ensureRule(ctx, []string{"-t", tableMangle, "-I", amnisChain, "1", "-j", s2sChain}); err != nil {
		return fmt.Errorf("firewall: link %s into %s: %w", s2sChain, amnisChain, err)
	}

	if err := m.applySubnetInboundOnce(ctx, anchor, inbound); err != nil {
		return err
	}

	m.log.Info("applied site-to-site subnet firewall rules",
		slog.String(logger.KeyOp, "firewall-apply"),
		slog.Int(logger.KeyCount, applied),
		slog.Int(logger.KeyRuleCount, len(inbound)))
	return nil
}

func (m *iptablesManager) applySubnetInboundOnce(ctx context.Context, anchor string, entries []s2sInboundEntry) error {
	if len(entries) == 0 {
		m.cleanupSubnetsInbound(ctx)
		return nil
	}
	m.ensureAmnisForward(ctx)
	_ = m.run(ctx, "-t", tableFilter, "-N", s2sInChain)
	_ = m.run(ctx, "-t", tableFilter, "-F", s2sInChain)
	for _, e := range entries {
		if err := m.run(ctx, "-t", tableFilter, "-A", s2sInChain, "-i", e.iface, "-s", e.cidr, "-o", anchor, "-j", "ACCEPT"); err != nil {
			return fmt.Errorf("firewall: s2s inbound %s (%s -> %s): %w", e.cidr, e.iface, anchor, err)
		}
	}
	if _, err := m.ensureRule(ctx, []string{"-t", tableFilter, "-A", amnisForwardChain, "-j", s2sInChain}); err != nil {
		return fmt.Errorf("firewall: link %s into %s: %w", s2sInChain, amnisForwardChain, err)
	}
	return nil
}

func resolveS2SInboundIfaces(explicit string, tracked []string) []string {
	iface := strings.TrimSpace(explicit)
	if iface != "" && !strings.HasPrefix(iface, "-") && !strings.ContainsAny(iface, " \t\r\n") {
		return []string{iface}
	}
	out := make([]string, 0, len(tracked))
	for _, t := range tracked {
		t = strings.TrimSpace(t)
		if t != "" && !strings.HasPrefix(t, "-") && !strings.ContainsAny(t, " \t\r\n") {
			out = append(out, t)
		}
	}
	return out
}

func (m *iptablesManager) cleanupSubnets(ctx context.Context) {
	m.deleteAll(ctx, "-t", tableMangle, "-D", amnisChain, "-j", s2sChain)
	_ = m.run(ctx, "-t", tableMangle, "-F", s2sChain)
	_ = m.run(ctx, "-t", tableMangle, "-X", s2sChain)
	m.cleanupSubnetsInbound(ctx)
}

func (m *iptablesManager) cleanupSubnetsInbound(ctx context.Context) {
	m.deleteAll(ctx, "-t", tableFilter, "-D", amnisForwardChain, "-j", s2sInChain)
	_ = m.run(ctx, "-t", tableFilter, "-F", s2sInChain)
	_ = m.run(ctx, "-t", tableFilter, "-X", s2sInChain)
}
