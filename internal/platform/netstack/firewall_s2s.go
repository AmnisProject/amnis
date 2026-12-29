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
	s2sChain         = "AMNIS_S2S"
	s2sInChain       = "AMNIS_S2S_IN"
	amnisInputChain  = "AMNIS_INPUT"
	s2sRouterInChain = "AMNIS_S2S_ROUTER_IN"
	chainInput       = "INPUT"
	chainOutput      = "OUTPUT"
)

type s2sInboundEntry struct {
	iface string
	cidr  string
}

// ApplySubnetRules installs explicit site-to-site IPv4 CIDR mangle marks in AMNIS_S2S
// inserted at position 1 of AMNIS_MANGLE (ahead of RFC1918 LAN RETURN rules) and OUTPUT,
// installs scoped inbound FORWARD rules in AMNIS_S2S_IN when AllowInbound is set, and
// installs opt-in router INPUT rules in AMNIS_S2S_ROUTER_IN when AllowRouterInput is set.
// When rules is empty, all S2S chains and jumps are cleanly removed.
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

	applied, inboundWanted, routerWanted := 0, 0, 0
	inbound := make([]s2sInboundEntry, 0, len(rules))
	routerIn := make([]s2sInboundEntry, 0, len(rules))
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
		if err := m.run(ctx, "-t", tableMangle, "-A", s2sChain, "-d", cidr, "-j", "ACCEPT"); err != nil {
			return fmt.Errorf("firewall: s2s accept %s: %w", cidr, err)
		}
		ifaces := resolveS2SInboundIfaces(r.Iface, trackedIfaces)
		if r.AllowInbound {
			inboundWanted++
			for _, iface := range ifaces {
				inbound = append(inbound, s2sInboundEntry{iface: iface, cidr: cidr})
			}
		}
		if r.AllowRouterInput {
			routerWanted++
			for _, iface := range ifaces {
				routerIn = append(routerIn, s2sInboundEntry{iface: iface, cidr: cidr})
			}
		}
		applied++
	}

	if applied == 0 {
		m.cleanupSubnets(ctx)
		return nil
	}

	m.setHasS2S(true)
	if err := m.ensureS2SJumpAtTop(ctx); err != nil {
		return fmt.Errorf("firewall: link %s into %s: %w", s2sChain, amnisChain, err)
	}
	if _, err := m.ensureRule(ctx, []string{"-t", tableMangle, "-I", chainOutput, "1", "-j", s2sChain}); err != nil {
		return fmt.Errorf("firewall: link %s into %s: %w", s2sChain, chainOutput, err)
	}

	if err := m.applySubnetInboundOnce(ctx, anchor, inbound, inboundWanted); err != nil {
		return err
	}
	if err := m.applySubnetRouterInputOnce(ctx, routerIn, routerWanted); err != nil {
		return err
	}

	m.log.Info("applied site-to-site subnet firewall rules",
		slog.String(logger.KeyOp, "firewall-apply"),
		slog.Int(logger.KeyCount, applied),
		slog.Int(logger.KeyRuleCount, len(inbound)+len(routerIn)))
	return nil
}

func (m *iptablesManager) ensureS2SJumpAtTop(ctx context.Context) error {
	added, err := m.ensureRule(ctx, []string{"-t", tableMangle, "-I", amnisChain, "1", "-j", s2sChain})
	if err != nil || added {
		return err
	}
	out, listErr := m.exec.Run(ctx, "iptables", "-t", tableMangle, "-S", amnisChain)
	if listErr != nil || len(out) == 0 {
		return nil
	}
	for raw := range strings.SplitSeq(string(out), "\n") {
		line := strings.TrimSpace(raw)
		if !strings.HasPrefix(line, "-A "+amnisChain+" ") {
			continue
		}
		if line == "-A "+amnisChain+" -j "+s2sChain {
			return nil
		}
		break
	}
	m.deleteAll(ctx, "-t", tableMangle, "-D", amnisChain, "-j", s2sChain)
	return m.run(ctx, "-t", tableMangle, "-I", amnisChain, "1", "-j", s2sChain)
}

func (m *iptablesManager) applySubnetInboundOnce(ctx context.Context, anchor string, entries []s2sInboundEntry, wanted int) error {
	if wanted == 0 {
		m.cleanupSubnetsInbound(ctx)
		return nil
	}
	if len(entries) == 0 {
		m.log.Warn("skipping S2S inbound FORWARD update: active VPN interface unresolved",
			slog.String(logger.KeyOp, "firewall-s2s"))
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

func (m *iptablesManager) applySubnetRouterInputOnce(ctx context.Context, entries []s2sInboundEntry, wanted int) error {
	if wanted == 0 {
		m.cleanupSubnetsRouterInput(ctx)
		return nil
	}
	if len(entries) == 0 {
		m.log.Warn("skipping S2S router INPUT update: active VPN interface unresolved",
			slog.String(logger.KeyOp, "firewall-s2s"))
		return nil
	}
	_ = m.run(ctx, "-t", tableFilter, "-N", amnisInputChain)
	_, _ = m.ensureRule(ctx, []string{"-t", tableFilter, "-I", chainInput, "1", "-j", amnisInputChain})
	_ = m.run(ctx, "-t", tableFilter, "-N", s2sRouterInChain)
	_ = m.run(ctx, "-t", tableFilter, "-F", s2sRouterInChain)
	for _, e := range entries {
		if err := m.run(ctx, "-t", tableFilter, "-A", s2sRouterInChain, "-i", e.iface, "-s", e.cidr, "-j", "ACCEPT"); err != nil {
			return fmt.Errorf("firewall: s2s router input %s (%s): %w", e.cidr, e.iface, err)
		}
	}
	if _, err := m.ensureRule(ctx, []string{"-t", tableFilter, "-A", amnisInputChain, "-j", s2sRouterInChain}); err != nil {
		return fmt.Errorf("firewall: link %s into %s: %w", s2sRouterInChain, amnisInputChain, err)
	}
	return nil
}

func (m *iptablesManager) setHasS2S(v bool) {
	m.mu.Lock()
	m.hasS2S = v
	m.mu.Unlock()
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
	m.setHasS2S(false)
	m.deleteAll(ctx, "-t", tableMangle, "-D", amnisChain, "-j", s2sChain)
	m.deleteAll(ctx, "-t", tableMangle, "-D", chainOutput, "-j", s2sChain)
	_ = m.run(ctx, "-t", tableMangle, "-F", s2sChain)
	_ = m.run(ctx, "-t", tableMangle, "-X", s2sChain)
	m.cleanupSubnetsInbound(ctx)
	m.cleanupSubnetsRouterInput(ctx)
}

func (m *iptablesManager) cleanupSubnetsInbound(ctx context.Context) {
	m.deleteAll(ctx, "-t", tableFilter, "-D", amnisForwardChain, "-j", s2sInChain)
	_ = m.run(ctx, "-t", tableFilter, "-F", s2sInChain)
	_ = m.run(ctx, "-t", tableFilter, "-X", s2sInChain)
}

func (m *iptablesManager) cleanupSubnetsRouterInput(ctx context.Context) {
	m.deleteAll(ctx, "-t", tableFilter, "-D", amnisInputChain, "-j", s2sRouterInChain)
	_ = m.run(ctx, "-t", tableFilter, "-F", s2sRouterInChain)
	_ = m.run(ctx, "-t", tableFilter, "-X", s2sRouterInChain)
	m.deleteAll(ctx, "-t", tableFilter, "-D", chainInput, "-j", amnisInputChain)
	_ = m.run(ctx, "-t", tableFilter, "-F", amnisInputChain)
	_ = m.run(ctx, "-t", tableFilter, "-X", amnisInputChain)
}
