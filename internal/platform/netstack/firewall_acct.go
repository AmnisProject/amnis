// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package netstack

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
)

const acctChain = "AMNIS_ACCT"

// SyncDeviceAccounting ensures target-less VPN-only accounting rules exist in filter/AMNIS_ACCT
// for each active LAN client IP. Existing counters are preserved (no flush), and direct WAN
// traffic never enters AMNIS_ACCT so Keenetic PPE/HWNAT remains 100% unaffected.
func (m *iptablesManager) SyncDeviceAccounting(ctx context.Context, vpnIface string, clientIPs []string) error {
	iface := strings.TrimSpace(vpnIface)
	if iface == "" {
		return nil
	}

	m.ensureAmnisForward(ctx)
	_ = m.run(ctx, "-t", tableFilter, "-N", acctChain)
	_, _ = m.ensureRule(ctx, []string{"-t", tableFilter, "-I", amnisForwardChain, "1", "-i", iface, "-j", acctChain})
	_, _ = m.ensureRule(ctx, []string{"-t", tableFilter, "-I", amnisForwardChain, "1", "-o", iface, "-j", acctChain})

	m.mu.Lock()
	m.acctIface = iface
	m.mu.Unlock()

	for _, rawIP := range clientIPs {
		ip := net.ParseIP(strings.TrimSpace(rawIP))
		if ip == nil || ip.To4() == nil {
			continue
		}
		ipStr := ip.To4().String()
		_, _ = m.ensureRule(ctx, []string{"-t", tableFilter, "-A", acctChain, "-i", iface, "-d", ipStr})
		_, _ = m.ensureRule(ctx, []string{"-t", tableFilter, "-A", acctChain, "-o", iface, "-s", ipStr})
	}
	return nil
}

// ReadDeviceAccounting reads cumulative VPN RX/TX byte counters per LAN IP from AMNIS_ACCT.
func (m *iptablesManager) ReadDeviceAccounting(ctx context.Context) (map[string]DeviceTraffic, error) {
	out, err := m.exec.Run(ctx, "iptables", "-t", tableFilter, "-L", acctChain, "-nvx")
	if err != nil {
		return nil, fmt.Errorf("firewall: read %s counters: %w", acctChain, err)
	}
	return parseAccountingOutput(string(out)), nil
}

// parseAccountingOutput parses `iptables -t filter -L AMNIS_ACCT -nvx` lines.
// Columns: pkts bytes [target] prot opt in out source destination.
// Target-less accounting rules omit the target column (8 fields instead of 9).
func parseAccountingOutput(raw string) map[string]DeviceTraffic {
	stats := make(map[string]DeviceTraffic)
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 8 {
			continue
		}
		// Skip header lines ("Chain AMNIS_ACCT...", "pkts bytes...").
		if _, err := strconv.ParseUint(fields[0], 10, 64); err != nil {
			continue
		}
		byteCount, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}

		// Locate in/out/src/dst from the tail (immune to empty target column).
		n := len(fields)
		inIface := fields[n-4]
		outIface := fields[n-3]
		srcIP := fields[n-2]
		dstIP := fields[n-1]

		if inIface != "*" && dstIP != "0.0.0.0/0" {
			cur := stats[dstIP]
			cur.VPNRxBytes += byteCount
			stats[dstIP] = cur
		} else if outIface != "*" && srcIP != "0.0.0.0/0" {
			cur := stats[srcIP]
			cur.VPNTxBytes += byteCount
			stats[srcIP] = cur
		}
	}
	return stats
}
