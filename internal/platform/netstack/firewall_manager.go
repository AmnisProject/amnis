// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package netstack

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

const (
	amnisChain        = "AMNIS_MANGLE"
	amnisForwardChain = "AMNIS_FORWARD"
	chainForward      = "FORWARD"
	tableMangle       = "mangle"
	tableNat          = "nat"
	tableFilter       = "filter"
	mainBridge        = "br0"
	markMaskHex       = "0xff"
)

type iptablesManager struct {
	mu              sync.Mutex
	log             *logger.Logger
	exec            Commander
	anchorBridge    string
	masqIfaces      []string
	acctIface       string
	appliedMarks    map[uint32]struct{}
	saveRuleApplied bool
	hasS2S          bool
	macMatchProbe   func(context.Context) bool
	retryDelay      time.Duration
}

// NewFirewallManager initializes a thread-safe iptables-based firewall orchestrator.
func NewFirewallManager(l *logger.Logger) FirewallManager {
	return &iptablesManager{
		log:  l.WithComponent("firewall-manager"),
		exec: &realCommander{},
	}
}

func (m *iptablesManager) SetAnchorBridge(bridge string) {
	m.mu.Lock()
	m.anchorBridge = strings.TrimSpace(bridge)
	m.mu.Unlock()
}

func (m *iptablesManager) applyMangleRulesOnce(ctx context.Context, mark uint32, ipsetName string, flushBefore bool) error {
	m.mu.Lock()
	anchor := m.anchorBridge
	hasS2S := m.hasS2S
	m.mu.Unlock()

	_ = m.run(ctx, "-t", tableMangle, "-N", amnisChain)
	if flushBefore {
		_ = m.run(ctx, "-t", tableMangle, "-F", amnisChain)
	}
	_ = m.run(ctx, "-t", tableMangle, "-N", devicesChain)
	if hasS2S {
		_ = m.run(ctx, "-t", tableMangle, "-N", s2sChain)
		_, _ = m.ensureRule(ctx, []string{"-t", tableMangle, "-I", amnisChain, "1", "-j", s2sChain})
	}

	// Use 8-bit mark mask (0xff) so Amnis fwmark (0x64..0x73) never clobbers KeeneticOS upper policy bits.
	markMask := fmt.Sprintf("0x%x/%s", mark, markMaskHex)
	saveRule := []string{"-t", tableMangle, "-A", amnisChain, "-j", "CONNMARK", "--save-mark", "--nfmask", markMaskHex, "--ctmask", markMaskHex}
	baseRules := [][]string{
		{"-t", tableMangle, "-A", amnisChain, "-d", "10.0.0.0/8", "-j", "RETURN"},
		{"-t", tableMangle, "-A", amnisChain, "-d", "172.16.0.0/12", "-j", "RETURN"},
		{"-t", tableMangle, "-A", amnisChain, "-d", "192.168.0.0/16", "-j", "RETURN"},
		{"-t", tableMangle, "-A", amnisChain, "-d", "224.0.0.0/4", "-j", "RETURN"},
		{"-t", tableMangle, "-A", amnisChain, "-j", "CONNMARK", "--restore-mark", "--nfmask", markMaskHex, "--ctmask", markMaskHex},
		{"-t", tableMangle, "-A", amnisChain, "-j", devicesChain},
	}
	markRule := []string{
		"-t", tableMangle, "-A", amnisChain, "-m", "mark", "--mark", "0x0/" + markMaskHex,
		"-m", "set", "--match-set", ipsetName, "dst", "-j", "MARK", "--set-xmark", markMask,
	}

	addedAny := false
	for _, args := range baseRules {
		added, err := m.ensureRule(ctx, args)
		if err != nil {
			return fmt.Errorf("firewall: apply rule %v: %w", args, err)
		}
		addedAny = addedAny || added
	}
	markAdded, err := m.ensureRule(ctx, markRule)
	if err != nil {
		return fmt.Errorf("firewall: apply rule %v: %w", markRule, err)
	}
	addedAny = addedAny || markAdded
	if markAdded && (m.trackMark(mark) > 1 || m.wasSaveRuleApplied()) {
		// Keep CONNMARK --save-mark at the tail of AMNIS_MANGLE after all MARK rules.
		_ = m.run(ctx, "-t", tableMangle, "-D", amnisChain, "-j", "CONNMARK", "--save-mark", "--nfmask", markMaskHex, "--ctmask", markMaskHex)
	}
	saveAdded, err := m.ensureRule(ctx, saveRule)
	if err != nil {
		return fmt.Errorf("firewall: apply rule %v: %w", saveRule, err)
	}
	m.markSaveRuleApplied()
	addedAny = addedAny || saveAdded

	var linkArgs []string
	if anchor != "" {
		linkArgs = []string{"-t", tableMangle, "-I", "PREROUTING", "1", "-i", anchor, "-j", amnisChain}
	} else {
		linkArgs = []string{"-t", tableMangle, "-I", "PREROUTING", "1", "-j", amnisChain}
	}
	linkAdded, err := m.ensureRule(ctx, linkArgs)
	if err != nil {
		return fmt.Errorf("firewall: link chain: %w", err)
	}
	if linkAdded {
		addedAny = true
	}

	if anchor != "" && anchor != mainBridge {
		_, _ = m.ensureRule(ctx, []string{"-t", tableFilter, "-I", chainForward, "1", "-i", anchor, "-o", mainBridge, "-j", "ACCEPT"})
		_, _ = m.ensureRule(ctx, []string{"-t", tableFilter, "-I", chainForward, "1", "-i", mainBridge, "-o", anchor, "-j", "ACCEPT"})
	}

	if addedAny {
		m.log.Info("applied conntrack-aware mangle rules",
			slog.String(logger.KeyOp, "firewall-apply"),
			slog.Uint64(logger.KeyMark, uint64(mark)),
			slog.String(logger.KeySet, ipsetName))
	}
	return nil
}

func (m *iptablesManager) ensureAmnisForward(ctx context.Context) {
	_ = m.run(ctx, "-t", tableFilter, "-N", amnisForwardChain)
	_, _ = m.ensureRule(ctx, []string{"-t", tableFilter, "-I", chainForward, "1", "-j", amnisForwardChain})
}

func (m *iptablesManager) EnableMasquerade(ctx context.Context, outIface string) error {
	m.log.Info("enabling NAT masquerade for tunnel interface",
		slog.String(logger.KeyOp, "firewall-apply"),
		slog.String(logger.KeyIface, outIface))

	args := []string{"-t", tableNat, "-A", "POSTROUTING", "-o", outIface, "-j", "MASQUERADE"}
	if _, err := m.ensureRule(ctx, args); err != nil {
		return fmt.Errorf("firewall: enable masquerade on %s: %w", outIface, err)
	}
	m.ensureAmnisForward(ctx)
	_, _ = m.ensureRule(ctx, []string{"-t", tableFilter, "-A", amnisForwardChain, "-o", outIface, "-j", "ACCEPT"})
	if _, err := m.ensureRule(ctx, []string{"-t", tableFilter, "-A", amnisForwardChain, "-i", outIface, "-m", "conntrack", "--ctstate", "RELATED,ESTABLISHED", "-j", "ACCEPT"}); err != nil {
		_, _ = m.ensureRule(ctx, []string{"-t", tableFilter, "-A", amnisForwardChain, "-i", outIface, "-m", "state", "--state", "RELATED,ESTABLISHED", "-j", "ACCEPT"})
	}
	_, _ = m.ensureRule(ctx, []string{"-t", tableMangle, "-I", chainForward, "1", "-o", outIface, "-p", "tcp", "--tcp-flags", "SYN,RST", "SYN", "-j", "TCPMSS", "--clamp-mss-to-pmtu"})
	_, _ = m.ensureRule(ctx, []string{"-t", tableMangle, "-I", chainForward, "1", "-i", outIface, "-p", "tcp", "--tcp-flags", "SYN,RST", "SYN", "-j", "TCPMSS", "--clamp-mss-to-pmtu"})

	m.mu.Lock()
	defer m.mu.Unlock()
	if slices.Contains(m.masqIfaces, outIface) {
		return nil
	}
	m.masqIfaces = append(m.masqIfaces, outIface)
	return nil
}

func (m *iptablesManager) Cleanup(ctx context.Context) error {
	m.log.Warn("cleaning up Amnis firewall rules", slog.String(logger.KeyOp, "firewall-cleanup"))

	m.mu.Lock()
	anchor := m.anchorBridge
	acctIface := m.acctIface
	ifaces := append([]string(nil), m.masqIfaces...)
	m.masqIfaces = nil
	m.acctIface = ""
	m.appliedMarks = nil
	m.saveRuleApplied = false
	m.mu.Unlock()

	// Remove all PREROUTING references to AMNIS_MANGLE across anchorBridge and br0..br9
	// so -X AMNIS_MANGLE succeeds even after a restart before SetAnchorBridge is called.
	bridges := make([]string, 0, 11)
	if anchor != "" {
		bridges = append(bridges, anchor)
	}
	for i := 0; i <= 9; i++ {
		br := fmt.Sprintf("br%d", i)
		if br != anchor {
			bridges = append(bridges, br)
		}
	}

	for _, br := range bridges {
		m.deleteAll(ctx, "-t", tableMangle, "-D", "PREROUTING", "-i", br, "-j", amnisChain)
		if br != mainBridge {
			m.deleteAll(ctx, "-t", tableFilter, "-D", chainForward, "-i", br, "-o", mainBridge, "-j", "ACCEPT")
			m.deleteAll(ctx, "-t", tableFilter, "-D", chainForward, "-i", mainBridge, "-o", br, "-j", "ACCEPT")
		}
	}
	m.deleteAll(ctx, "-t", tableMangle, "-D", "PREROUTING", "-j", amnisChain)
	m.cleanupSubnets(ctx)
	_ = m.run(ctx, "-t", tableMangle, "-F", amnisChain)
	_ = m.run(ctx, "-t", tableMangle, "-F", devicesChain)
	_ = m.run(ctx, "-t", tableMangle, "-X", devicesChain)
	_ = m.run(ctx, "-t", tableMangle, "-X", amnisChain)

	// Always include awg0 in cleanup in addition to tracked masquerade interfaces.
	if !slices.Contains(ifaces, "awg0") {
		ifaces = append(ifaces, "awg0")
	}

	for _, iface := range ifaces {
		m.deleteAll(ctx, "-t", tableNat, "-D", "POSTROUTING", "-o", iface, "-j", "MASQUERADE")
		m.deleteAll(ctx, "-t", tableFilter, "-D", chainForward, "-o", iface, "-j", "ACCEPT")
		m.deleteAll(ctx, "-t", tableFilter, "-D", chainForward, "-i", iface, "-m", "conntrack", "--ctstate", "RELATED,ESTABLISHED", "-j", "ACCEPT")
		m.deleteAll(ctx, "-t", tableFilter, "-D", chainForward, "-i", iface, "-m", "state", "--state", "RELATED,ESTABLISHED", "-j", "ACCEPT")
		m.deleteAll(ctx, "-t", tableFilter, "-D", chainForward, "-i", iface, "-j", "ACCEPT")
		m.deleteAll(ctx, "-t", tableFilter, "-D", chainForward, "-i", iface, "-j", acctChain)
		m.deleteAll(ctx, "-t", tableFilter, "-D", chainForward, "-o", iface, "-j", acctChain)
		m.deleteAll(ctx, "-t", tableMangle, "-D", chainForward, "-o", iface, "-p", "tcp", "--tcp-flags", "SYN,RST", "SYN", "-j", "TCPMSS", "--clamp-mss-to-pmtu")
		m.deleteAll(ctx, "-t", tableMangle, "-D", chainForward, "-i", iface, "-p", "tcp", "--tcp-flags", "SYN,RST", "SYN", "-j", "TCPMSS", "--clamp-mss-to-pmtu")
	}
	if acctIface != "" {
		m.deleteAll(ctx, "-t", tableFilter, "-D", chainForward, "-i", acctIface, "-j", acctChain)
		m.deleteAll(ctx, "-t", tableFilter, "-D", chainForward, "-o", acctIface, "-j", acctChain)
	}
	m.deleteAll(ctx, "-t", tableFilter, "-D", chainForward, "-j", amnisForwardChain)
	_ = m.run(ctx, "-t", tableFilter, "-F", amnisForwardChain)
	_ = m.run(ctx, "-t", tableFilter, "-X", amnisForwardChain)
	_ = m.run(ctx, "-t", tableFilter, "-F", acctChain)
	_ = m.run(ctx, "-t", tableFilter, "-X", acctChain)
	m.cleanupQUIC(ctx)

	return nil
}
