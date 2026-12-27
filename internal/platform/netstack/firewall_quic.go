// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package netstack

import "context"

const quicChain = "AMNIS_QUIC"

// SetBlockQUIC toggles UDP/443 (QUIC/HTTP3) rejection for VPN-marked flows (0x64..0x73).
// Sending ICMP Port Unreachable forces SmartTube/AndroidTV and browsers to fall back to TCP/HTTP2
// immediately so TCPMSS clamping applies cleanly on MTU-1340 AWG tunnels; direct WAN stays untouched.
func (m *iptablesManager) SetBlockQUIC(ctx context.Context, enabled bool) error {
	if !enabled {
		m.cleanupQUIC(ctx)
		return nil
	}
	return m.retryOnChainFlush(ctx, "firewall-quic", func() error {
		return m.enableBlockQUICOnce(ctx)
	})
}

func (m *iptablesManager) enableBlockQUICOnce(ctx context.Context) error {
	_ = m.run(ctx, "-t", tableFilter, "-N", quicChain)
	_ = m.run(ctx, "-t", tableFilter, "-F", quicChain)
	if err := m.run(ctx, "-t", tableFilter, "-A", quicChain,
		"-m", "mark", "!", "--mark", "0x0/0xff",
		"-j", "REJECT", "--reject-with", "icmp-port-unreachable",
	); err != nil {
		// Fallback to DROP if xt_REJECT is unavailable on a kernel build.
		if dropErr := m.run(ctx, "-t", tableFilter, "-A", quicChain,
			"-m", "mark", "!", "--mark", "0x0/0xff", "-j", "DROP",
		); dropErr != nil {
			return dropErr
		}
	}
	m.ensureAmnisForward(ctx)
	_, err := m.ensureRule(ctx, []string{"-t", tableFilter, "-I", amnisForwardChain, "1", "-p", "udp", "--dport", "443", "-j", quicChain})
	return err
}

func (m *iptablesManager) cleanupQUIC(ctx context.Context) {
	m.deleteAll(ctx, "-t", tableFilter, "-D", amnisForwardChain, "-p", "udp", "--dport", "443", "-j", quicChain)
	m.deleteAll(ctx, "-t", tableFilter, "-D", chainForward, "-p", "udp", "--dport", "443", "-j", quicChain)
	_ = m.run(ctx, "-t", tableFilter, "-F", quicChain)
	_ = m.run(ctx, "-t", tableFilter, "-X", quicChain)
}
