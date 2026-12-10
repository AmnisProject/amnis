// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package openwrt

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/AmnisProject/amnis/internal/platform/netstack"
)

// SyncDeviceAccounting appends non-destructive VPN-only accounting rules in `amnis_acct`
// for newly seen LAN clients while preserving existing byte counters.
func (m *NFTFirewallManager) SyncDeviceAccounting(ctx context.Context, vpnIface string, clientIPs []string) error {
	iface := strings.TrimSpace(vpnIface)
	if !isValidIfaceName(iface) {
		return nil
	}

	m.mu.Lock()
	ifaceChanged := m.acctIface != iface
	if ifaceChanged {
		m.acctIface = iface
		m.acctClients = make(map[string]struct{}, len(clientIPs))
	}

	var newIPs []string
	for _, rawIP := range clientIPs {
		ip := net.ParseIP(strings.TrimSpace(rawIP))
		if ip == nil || ip.To4() == nil {
			continue
		}
		ipStr := ip.To4().String()
		if _, exists := m.acctClients[ipStr]; exists {
			continue
		}
		m.acctClients[ipStr] = struct{}{}
		newIPs = append(newIPs, ipStr)
	}

	if !ifaceChanged && len(newIPs) == 0 {
		m.mu.Unlock()
		return nil
	}

	var b strings.Builder
	m.writeBootstrapLocked(&b)
	if ifaceChanged {
		fmt.Fprintf(&b, "flush chain inet %s %s\n", m.table, chainAcct)
	}
	for _, ipStr := range newIPs {
		fmt.Fprintf(&b, "add rule inet %s %s iifname %q ip daddr %s counter comment \"rx:%s\"\n",
			m.table, chainAcct, iface, ipStr, ipStr)
		fmt.Fprintf(&b, "add rule inet %s %s oifname %q ip saddr %s counter comment \"tx:%s\"\n",
			m.table, chainAcct, iface, ipStr, ipStr)
	}
	script := b.String()
	m.mu.Unlock()

	if _, err := m.exec.RunStdin(ctx, script, "nft", "-f", "-"); err != nil {
		return fmt.Errorf("nftfw: sync device accounting: %w", err)
	}
	return nil
}

// ReadDeviceAccounting parses cumulative VPN RX/TX byte counters from `amnis_acct`.
func (m *NFTFirewallManager) ReadDeviceAccounting(ctx context.Context) (map[string]netstack.DeviceTraffic, error) {
	out, err := m.exec.Run(ctx, "nft", "list", "chain", "inet", m.table, chainAcct)
	if err != nil {
		if isNFTNotFound(err) {
			return map[string]netstack.DeviceTraffic{}, nil
		}
		return nil, fmt.Errorf("nftfw: read %s counters: %w", chainAcct, err)
	}
	return parseNFTAccountingOutput(string(out)), nil
}

func parseNFTAccountingOutput(raw string) map[string]netstack.DeviceTraffic {
	stats := make(map[string]netstack.DeviceTraffic)
	for _, line := range strings.Split(raw, "\n") {
		idx := strings.Index(line, "counter packets ")
		if idx < 0 {
			continue
		}
		fields := strings.Fields(line[idx:])
		// Expected: counter packets <pkts> bytes <bytes> comment "rx:<ip>"
		if len(fields) < 7 || fields[3] != "bytes" {
			continue
		}
		byteCount, err := strconv.ParseUint(fields[4], 10, 64)
		if err != nil {
			continue
		}
		cIdx := strings.Index(line, `comment "`)
		if cIdx < 0 {
			continue
		}
		rest := line[cIdx+len(`comment "`):]
		end := strings.IndexByte(rest, '"')
		if end <= 0 {
			continue
		}
		tag := rest[:end]
		if ip, ok := strings.CutPrefix(tag, "rx:"); ok {
			cur := stats[ip]
			cur.VPNRxBytes += byteCount
			stats[ip] = cur
		} else if ip, ok := strings.CutPrefix(tag, "tx:"); ok {
			cur := stats[ip]
			cur.VPNTxBytes += byteCount
			stats[ip] = cur
		}
	}
	return stats
}
