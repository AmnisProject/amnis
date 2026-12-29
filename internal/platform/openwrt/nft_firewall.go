// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package openwrt

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
)

const (
	chainPrerouting  = "prerouting"
	chainOutput      = "output"
	chainForward     = "forward"
	chainPostrouting = "postrouting"
	chainS2S         = "amnis_s2s"
	chainDevices     = "amnis_devices"
	chainQUIC        = "amnis_quic"
	chainAcct        = "amnis_acct"

	// BackendNFTEther indicates native nftables `ether saddr` MAC matching.
	BackendNFTEther = "nft_ether"
)

var _ netstack.FirewallManager = (*NFTFirewallManager)(nil)

// NFTFirewallManager implements netstack.FirewallManager over an isolated `table inet amnis`
// with minimal, self-cleaning `fw4` forward accept hooks for VPN tunnel interfaces.
type NFTFirewallManager struct {
	mu                  sync.Mutex
	log                 *logger.Logger
	exec                Commander
	table               string
	fw4IncludePath      string
	fw4InputIncludePath string
	anchorBridge        string
	mangleRoutes        map[uint32]string
	masqIfaces          map[string]struct{}
	s2sRules            []netstack.SubnetRule
	blockQUIC           bool
	acctIface           string
	acctClients         map[string]struct{}
}

// NewNFTFirewallManager constructs an nftables-backed FirewallManager for OpenWrt fw4.
func NewNFTFirewallManager(l *logger.Logger) *NFTFirewallManager {
	if l == nil {
		l = logger.NewDiscard()
	}
	return &NFTFirewallManager{
		log:                 l.WithComponent("openwrt-nftfw"),
		exec:                realCommander{},
		table:               NFTTableName,
		fw4IncludePath:      fw4ForwardIncludePath,
		fw4InputIncludePath: fw4InputIncludePath,
		anchorBridge:        DefaultBridge,
		mangleRoutes:        make(map[uint32]string),
		masqIfaces:          make(map[string]struct{}),
		acctClients:         make(map[string]struct{}),
	}
}

// SetAnchorBridge sets the LAN bridge interface matched in prerouting (defaults to br-lan).
func (m *NFTFirewallManager) SetAnchorBridge(bridge string) {
	b := strings.TrimSpace(bridge)
	if b == "" {
		b = DefaultBridge
	}
	m.mu.Lock()
	m.anchorBridge = b
	m.mu.Unlock()
}

// ApplyMangleRules atomically ensures table/chains/set exist and rebuilds the prerouting mangle chain
// across all registered route marks (0x64..0x73).
func (m *NFTFirewallManager) ApplyMangleRules(ctx context.Context, mark uint32, ipsetName string) error {
	if !isValidNFTIdent(ipsetName) {
		return fmt.Errorf("nftfw: invalid set name %q", ipsetName)
	}
	if mark == 0 {
		mark = config.DefaultFwmark
	}

	m.mu.Lock()
	prev, hadPrev := m.mangleRoutes[mark]
	m.mangleRoutes[mark] = ipsetName
	script := m.buildPreroutingScriptLocked()
	_, err := m.exec.RunStdin(ctx, script, "nft", "-f", "-")
	if err != nil {
		if hadPrev {
			m.mangleRoutes[mark] = prev
		} else {
			delete(m.mangleRoutes, mark)
		}
		m.mu.Unlock()
		return fmt.Errorf("nftfw: apply mangle rules (mark=0x%x, set=%s): %w", mark, ipsetName, err)
	}
	m.mu.Unlock()
	m.log.Info("applied nftables conntrack-aware mangle rules",
		slog.String(logger.KeyOp, "firewall-apply"),
		slog.Uint64(logger.KeyMark, uint64(mark)),
		slog.String(logger.KeySet, ipsetName))
	return nil
}

// EnableMasquerade enables NAT masquerade, FORWARD accept, and bidirectional TCPMSS clamping
// for a VPN tunnel interface.
func (m *NFTFirewallManager) EnableMasquerade(ctx context.Context, outIface string) error {
	iface := strings.TrimSpace(outIface)
	if !isValidIfaceName(iface) {
		return fmt.Errorf("nftfw: invalid interface name %q", outIface)
	}

	m.mu.Lock()
	_, existed := m.masqIfaces[iface]
	m.masqIfaces[iface] = struct{}{}
	ifaces := make([]string, 0, len(m.masqIfaces))
	for k := range m.masqIfaces {
		ifaces = append(ifaces, k)
	}
	script := m.buildForwardAndPostScriptLocked()
	_, err := m.exec.RunStdin(ctx, script, "nft", "-f", "-")
	if err != nil {
		if !existed {
			delete(m.masqIfaces, iface)
		}
		m.mu.Unlock()
		return fmt.Errorf("nftfw: enable masquerade on %s: %w", iface, err)
	}
	m.syncFW4ForwardRules(ctx, ifaces)
	m.mu.Unlock()
	m.log.Info("enabled nftables masquerade and tcpmss clamping",
		slog.String(logger.KeyOp, "firewall-apply"),
		slog.String(logger.KeyIface, iface))
	return nil
}

// Cleanup atomically destroys the entire `table inet amnis` and removes Amnis rules from `fw4`.
func (m *NFTFirewallManager) Cleanup(ctx context.Context) error {
	m.log.Warn("cleaning up Amnis nftables table", slog.String(logger.KeyOp, "firewall-cleanup"))

	m.mu.Lock()
	defer m.mu.Unlock()
	m.mangleRoutes = make(map[uint32]string)
	m.masqIfaces = make(map[string]struct{})
	m.s2sRules = nil
	m.acctIface = ""
	m.acctClients = make(map[string]struct{})
	m.blockQUIC = false

	m.syncFW4ForwardRules(ctx, nil)
	if _, err := m.exec.Run(ctx, "nft", "delete", "table", "inet", m.table); err != nil && !isNFTNotFound(err) {
		return fmt.Errorf("nftfw: delete table inet %s: %w", m.table, err)
	}
	return nil
}

func (m *NFTFirewallManager) writeBootstrapLocked(b *strings.Builder) {
	fmt.Fprintf(b, "add table inet %s\n", m.table)
	fmt.Fprintf(b, "add chain inet %s %s\n", m.table, chainS2S)
	fmt.Fprintf(b, "add chain inet %s %s\n", m.table, chainDevices)
	fmt.Fprintf(b, "add chain inet %s %s\n", m.table, chainQUIC)
	fmt.Fprintf(b, "add chain inet %s %s\n", m.table, chainAcct)
	fmt.Fprintf(b, "add chain inet %s %s { type filter hook prerouting priority mangle; policy accept; }\n", m.table, chainPrerouting)
	fmt.Fprintf(b, "add chain inet %s %s { type route hook output priority mangle; policy accept; }\n", m.table, chainOutput)
	fmt.Fprintf(b, "add chain inet %s %s { type filter hook forward priority -10; policy accept; }\n", m.table, chainForward)
	fmt.Fprintf(b, "add chain inet %s %s { type nat hook postrouting priority srcnat; policy accept; }\n", m.table, chainPostrouting)
}

func (m *NFTFirewallManager) buildPreroutingScriptLocked() string {
	var b strings.Builder
	m.writeBootstrapLocked(&b)

	marks := make([]uint32, 0, len(m.mangleRoutes))
	for mk := range m.mangleRoutes {
		marks = append(marks, mk)
	}
	slices.Sort(marks)
	for _, mk := range marks {
		setName := m.mangleRoutes[mk]
		fmt.Fprintf(&b, "add set inet %s %s { type ipv4_addr; flags interval; auto-merge; }\n", m.table, setName)
	}

	fmt.Fprintf(&b, "flush chain inet %s %s\n", m.table, chainPrerouting)
	if m.anchorBridge != "" && isValidIfaceName(m.anchorBridge) {
		fmt.Fprintf(&b, "add rule inet %s %s iifname != %q return\n", m.table, chainPrerouting, m.anchorBridge)
	}
	fmt.Fprintf(&b, "add rule inet %s %s jump %s\n", m.table, chainPrerouting, chainS2S)
	fmt.Fprintf(&b, "add rule inet %s %s ip daddr { 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16, 224.0.0.0/4 } return\n", m.table, chainPrerouting)

	for _, mk := range marks {
		fmt.Fprintf(&b, "add rule inet %s %s ct mark & %s == 0x%x meta mark set meta mark & %s | 0x%x\n",
			m.table, chainPrerouting, markMaskHex, mk, markClear, mk)
	}
	fmt.Fprintf(&b, "add rule inet %s %s jump %s\n", m.table, chainPrerouting, chainDevices)

	for _, mk := range marks {
		setName := m.mangleRoutes[mk]
		fmt.Fprintf(&b, "add rule inet %s %s meta mark & %s == 0 ip daddr @%s meta mark set meta mark & %s | 0x%x\n",
			m.table, chainPrerouting, markMaskHex, setName, markClear, mk)
	}
	for _, mk := range marks {
		fmt.Fprintf(&b, "add rule inet %s %s meta mark & %s == 0x%x ct mark set ct mark & %s | 0x%x\n",
			m.table, chainPrerouting, markMaskHex, mk, markClear, mk)
	}
	fmt.Fprintf(&b, "flush chain inet %s %s\n", m.table, chainOutput)
	fmt.Fprintf(&b, "add rule inet %s %s jump %s\n", m.table, chainOutput, chainS2S)
	return b.String()
}

func (m *NFTFirewallManager) buildForwardAndPostScriptLocked() string {
	var b strings.Builder
	m.writeBootstrapLocked(&b)

	ifaces := make([]string, 0, len(m.masqIfaces))
	for iface := range m.masqIfaces {
		ifaces = append(ifaces, iface)
	}
	sort.Strings(ifaces)

	fmt.Fprintf(&b, "flush chain inet %s %s\n", m.table, chainForward)
	fmt.Fprintf(&b, "add rule inet %s %s jump %s\n", m.table, chainForward, chainQUIC)
	fmt.Fprintf(&b, "add rule inet %s %s jump %s\n", m.table, chainForward, chainAcct)
	for _, iface := range ifaces {
		fmt.Fprintf(&b, "add rule inet %s %s oifname %q tcp flags syn / syn,rst tcp option maxseg size set rt mtu\n", m.table, chainForward, iface)
		fmt.Fprintf(&b, "add rule inet %s %s iifname %q tcp flags syn / syn,rst tcp option maxseg size set rt mtu\n", m.table, chainForward, iface)
		fmt.Fprintf(&b, "add rule inet %s %s oifname %q accept\n", m.table, chainForward, iface)
		fmt.Fprintf(&b, "add rule inet %s %s iifname %q ct state established,related accept\n", m.table, chainForward, iface)
	}
	m.writeS2SInboundForwardLocked(&b)

	fmt.Fprintf(&b, "flush chain inet %s %s\n", m.table, chainPostrouting)
	for _, iface := range ifaces {
		fmt.Fprintf(&b, "add rule inet %s %s oifname %q masquerade\n", m.table, chainPostrouting, iface)
	}
	return b.String()
}
