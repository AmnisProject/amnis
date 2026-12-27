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

const s2sChain = "AMNIS_S2S"

// ApplySubnetRules installs explicit site-to-site IPv4 CIDR mangle marks in AMNIS_S2S
// inserted at position 1 of AMNIS_MANGLE (ahead of RFC1918 LAN RETURN rules).
// When rules is empty, AMNIS_S2S is cleanly removed so zero overhead remains in AMNIS_MANGLE.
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

	applied := 0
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

	m.log.Info("applied site-to-site subnet mangle rules",
		slog.String(logger.KeyOp, "firewall-apply"),
		slog.Int(logger.KeyCount, applied))
	return nil
}

func (m *iptablesManager) cleanupSubnets(ctx context.Context) {
	m.deleteAll(ctx, "-t", tableMangle, "-D", amnisChain, "-j", s2sChain)
	_ = m.run(ctx, "-t", tableMangle, "-F", s2sChain)
	_ = m.run(ctx, "-t", tableMangle, "-X", s2sChain)
}
