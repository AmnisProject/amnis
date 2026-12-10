// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package keenetic

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
	"github.com/AmnisProject/amnis/internal/platform/rci"
)

var createNetworkManager = netstack.NewManager

// ProvisionService captures pre-Amnis bridge DNS servers and applies DoH + ISP DNS hardening via RCI.
func ProvisionService(ctx context.Context, client rci.KeeneticClient, report *AuditReport, doHURLs []string) (mark uint32, tableID int, dnsSnapshot []string, err error) {
	mark = config.DefaultFwmark
	tableID = config.DefaultTableID

	var bridgeName string
	if report != nil {
		bridgeName = report.SelectedBridge
	}
	if bridgeName != "" {
		dnsSnapshot = captureBridgeDNS(ctx, client, bridgeName)
	}

	if len(doHURLs) > 0 {
		if report == nil || report.Components.HasDOH {
			_ = client.ConfigureDoH(ctx, doHURLs)
		}
		if bridgeName != "" {
			_ = client.MuteInterfaceDNS(ctx, bridgeName)
		}
		_ = client.MuteInterfaceDNS(ctx, "ISP")
	}
	return mark, tableID, dnsSnapshot, nil
}

func captureBridgeDNS(ctx context.Context, client rci.KeeneticClient, bridgeName string) []string {
	ifaces, err := client.GetInterfaces(ctx)
	if err != nil {
		return nil
	}
	for i := range ifaces {
		if ifaces[i].ID != bridgeName {
			continue
		}
		ip := ifaces[i].IP
		if ip == nil || len(ip.NameServer) == 0 {
			return nil
		}
		servers := make([]string, 0, len(ip.NameServer))
		for _, ns := range ip.NameServer {
			if ns.Address != "" {
				servers = append(servers, ns.Address)
			}
		}
		return servers
	}
	return nil
}

// DeprovisionOptions controls which router-level RCI settings are reverted on deprovision.
type DeprovisionOptions struct {
	ClearDoH    bool
	RestoreIPv6 bool
}

// DisableWANIPv6 disables IPv6 (ipv6cp) on active PPPoE WAN interfaces instead of LAN bridges.
func DisableWANIPv6(ctx context.Context, client rci.KeeneticClient) {
	if client == nil {
		return
	}
	ifaces, err := client.GetInterfaces(ctx)
	if err != nil {
		_ = client.DisableIPv6(ctx, "PPPoE0")
		return
	}
	for i := range ifaces {
		if strings.HasPrefix(ifaces[i].ID, "PPPoE") || strings.EqualFold(ifaces[i].Type, "PPPoE") {
			_ = client.DisableIPv6(ctx, ifaces[i].ID)
		}
	}
}

// DeprovisionService clears Amnis DoH upstreams, restores bridge DNS from snapshot, and re-enables IPv6.
func DeprovisionService(ctx context.Context, client rci.KeeneticClient, bridgeName string, dnsSnapshot []string) {
	DeprovisionServiceWithOptions(ctx, client, bridgeName, dnsSnapshot, DeprovisionOptions{
		ClearDoH:    true,
		RestoreIPv6: true,
	})
}

// DeprovisionServiceWithOptions selectively restores RCI DNS and IPv6 settings without clobbering unrelated router config.
func DeprovisionServiceWithOptions(ctx context.Context, client rci.KeeneticClient, bridgeName string, dnsSnapshot []string, opts DeprovisionOptions) {
	if client == nil {
		return
	}
	if opts.ClearDoH {
		_ = client.ConfigureDoH(ctx, []string{})
	}
	if bridgeName != "" && (opts.ClearDoH || len(dnsSnapshot) > 0) {
		_ = client.RestoreInterfaceDNS(ctx, bridgeName, dnsSnapshot)
	}
	if opts.RestoreIPv6 {
		_ = client.SetIPv6State(ctx, true)
	}
	_ = client.Save(ctx)
}

func runCommand(ctx context.Context, name string, args ...string) error {
	out, err := execCommand(ctx, name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("cmd '%s %s' failed: %w (out: %s)", name, strings.Join(args, " "), err, string(out))
	}
	return nil
}

// FlushKernelRules removes Amnis NAT DNAT, mangle, IPSet, and PBR artifacts from the kernel.
func FlushKernelRules(ctx context.Context, markStr string, bridgeID, tableID, listenPort int) {
	log := logger.FromContext(ctx).WithComponent("keenetic-cleanup")
	if listenPort <= 0 {
		listenPort = config.DefaultListenPort
	}
	bridgeDev := fmt.Sprintf("br%d", bridgeID)
	dnatDst := fmt.Sprintf("127.0.0.1:%d", listenPort)

	log.Info("restoring linux networking state",
		slog.String(logger.KeyOp, logger.OpCleanup),
		slog.String(logger.KeyIface, bridgeDev),
		slog.Int(logger.KeyTable, tableID))

	for _, proto := range []string{"udp", "tcp"} {
		for range 8 {
			if err := runCommand(ctx, "iptables", "-w", "-t", "nat", "-D", "PREROUTING",
				"-i", bridgeDev, "!", "-s", "127.0.0.0/8", "-p", proto, "--dport", "53",
				"-j", "DNAT", "--to-destination", dnatDst); err != nil {
				break
			}
		}
	}

	mgr := createNetworkManager(log, netstack.NewIPSetManager(log))
	_ = mgr.Firewall().Cleanup(ctx)
	_ = mgr.IPSet().Destroy(ctx, config.DefaultIPSetName)
	_ = mgr.IPSet().Destroy(ctx, "amnis_devices")

	mark64, _ := strconv.ParseUint(strings.TrimPrefix(markStr, "0x"), 16, 32)
	mark := uint32(mark64)

	_ = mgr.Network().DeleteRule(netstack.RuleConfig{Mark: mark, Mask: 0xff, Table: tableID, Priority: config.DefaultPBRPriority})
	_ = mgr.Network().DeleteRule(netstack.RuleConfig{Mark: mark, Table: tableID, Priority: config.DefaultPBRPriority})
	_ = mgr.Network().DeleteRoute(netstack.RouteConfig{Table: tableID, Default: true, Type: netstack.RouteProhibit, Metric: 100})
	_ = runCommand(ctx, "ip", "rule", "del", "table", strconv.Itoa(tableID))
	_ = runCommand(ctx, "ip", "route", "flush", "table", strconv.Itoa(tableID))

	log.Info("linux networking state restored", slog.String(logger.KeyOp, logger.OpCleanup))
}

// PurgeKVAS stops and removes conflicting KVAS packages, hooks, iptables rules, and ipsets.
func PurgeKVAS(ctx context.Context) error {
	log := logger.FromContext(ctx).WithComponent("keenetic-cleanup")
	log.Warn("purging conflicting KVAS installation", slog.String(logger.KeyOp, logger.OpCleanup))

	script := strings.Join([]string{
		`for s in /opt/etc/init.d/S*kvas*; do [ -x "$s" ] && "$s" stop 2>/dev/null || true; done`,
		`opkg remove --force-removal-of-dependent-packages kvas 2>/dev/null || true`,
		`rm -rf /opt/apps/kvas /opt/bin/kvas /opt/sbin/kvas /opt/etc/kvas* /opt/etc/init.d/S*kvas*`,
		`rm -f /opt/etc/ndm/netfilter.d/*kvas* /opt/etc/ndm/ifstatechanged.d/*kvas* /opt/etc/ndm/wan.d/*kvas*`,
		`for tbl in nat mangle; do iptables-save -t "$tbl" 2>/dev/null | grep -F KVAS | grep '^-A ' | sed 's/^-A /-D /' | while IFS= read -r rule; do set -f; iptables -w -t "$tbl" $rule 2>/dev/null || true; set +f; done; done`,
		`iptables -w -t nat -F KVAS_DNS 2>/dev/null || true`,
		`iptables -w -t nat -X KVAS_DNS 2>/dev/null || true`,
		`iptables -w -t mangle -F KVAS 2>/dev/null || true`,
		`iptables -w -t mangle -X KVAS 2>/dev/null || true`,
		`ipset destroy kvas 2>/dev/null || true`,
		`ipset destroy unblock 2>/dev/null || true`,
	}, "; ")

	if err := runCommand(ctx, "sh", "-c", script); err != nil {
		return fmt.Errorf("purge-kvas failed: %w", err)
	}
	log.Info("KVAS successfully removed", slog.String(logger.KeyOp, logger.OpCleanup))
	return nil
}
