// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package openwrt

import (
	"bufio"
	"context"
	"encoding/json"
	"math"
	"os"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/devices"
	"github.com/AmnisProject/amnis/internal/core/platform"
)

const (
	defaultLeasesPath = "/tmp/dhcp.leases"
	defaultARPPath    = "/proc/net/arp"
)

var (
	_ platform.HostDiscovery = (*HostDiscovery)(nil)
	_ devices.HotspotSource  = (*HostDiscovery)(nil)
)

// HostDiscovery enumerates LAN clients on OpenWrt by merging dnsmasq DHCP leases,
// kernel ARP neighbor state, and optional LuCI ubus host hints (works with or without LuCI).
type HostDiscovery struct {
	exec       Commander
	leasesPath string
	arpPath    string
}

// NewHostDiscovery constructs an OpenWrt LAN host discovery adapter.
func NewHostDiscovery() *HostDiscovery {
	return &HostDiscovery{
		exec:       realCommander{},
		leasesPath: defaultLeasesPath,
		arpPath:    defaultARPPath,
	}
}

// ListHosts returns all discovered LAN clients as platform-neutral DiscoveredHost records.
func (h *HostDiscovery) ListHosts(ctx context.Context) ([]platform.DiscoveredHost, error) {
	byMAC := make(map[string]platform.DiscoveredHost)

	// 1. Base layer: dnsmasq /tmp/dhcp.leases.
	if data, err := os.ReadFile(h.leasesPath); err == nil {
		mergeDHCPLeases(byMAC, string(data))
	}

	// 2. Kernel ARP table: adds static-IP clients and liveness (flags != 0x0).
	if data, err := os.ReadFile(h.arpPath); err == nil {
		mergeARPTable(byMAC, string(data))
	}

	// 3. Optional ubus luci-rpc getHostHints enrichment (best-effort; ignored if LuCI is absent).
	if h.exec != nil {
		if out, err := h.exec.Run(ctx, "ubus", "call", "luci-rpc", "getHostHints"); err == nil && len(out) > 0 {
			mergeUbusHostHints(byMAC, out)
		}
	}

	out := make([]platform.DiscoveredHost, 0, len(byMAC))
	for _, host := range byMAC {
		out = append(out, host)
	}
	return out, nil
}

// ListHotspotHosts adapts ListHosts to devices.HotspotSource for devices.Tracker.
func (h *HostDiscovery) ListHotspotHosts(ctx context.Context) ([]devices.HotspotHost, error) {
	hosts, err := h.ListHosts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]devices.HotspotHost, 0, len(hosts))
	for _, host := range hosts {
		out = append(out, devices.HotspotHost{
			MAC:       host.MAC,
			IP:        host.IP,
			Name:      host.Name,
			Hostname:  host.Hostname,
			Interface: host.Interface,
			Active:    host.Active,
			RxBytes:   clampUint64ToInt64(host.RxBytes),
			TxBytes:   clampUint64ToInt64(host.TxBytes),
		})
	}
	return out, nil
}

func clampUint64ToInt64(v uint64) int64 {
	if v > math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(v)
}

func mergeDHCPLeases(dst map[string]platform.DiscoveredHost, raw string) {
	sc := bufio.NewScanner(strings.NewReader(raw))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 4 {
			continue
		}
		mac, err := config.NormalizeMAC(fields[1])
		if err != nil {
			continue
		}
		ip := strings.TrimSpace(fields[2])
		hostname := strings.TrimSpace(fields[3])
		if hostname == "*" {
			hostname = ""
		}
		cur := dst[mac]
		cur.MAC = mac
		if ip != "" {
			cur.IP = ip
		}
		if hostname != "" {
			cur.Hostname = hostname
			if cur.Name == "" {
				cur.Name = hostname
			}
		}
		dst[mac] = cur
	}
}

func mergeARPTable(dst map[string]platform.DiscoveredHost, raw string) {
	sc := bufio.NewScanner(strings.NewReader(raw))
	first := true
	for sc.Scan() {
		if first {
			first = false
			continue
		}
		fields := strings.Fields(sc.Text())
		if len(fields) < 6 {
			continue
		}
		ip := strings.TrimSpace(fields[0])
		flags := strings.TrimSpace(fields[2])
		macRaw := strings.TrimSpace(fields[3])
		iface := strings.TrimSpace(fields[5])
		if macRaw == "00:00:00:00:00:00" || !isLANHostInterface(iface) {
			continue
		}
		mac, err := config.NormalizeMAC(macRaw)
		if err != nil {
			continue
		}
		cur := dst[mac]
		cur.MAC = mac
		if ip != "" {
			cur.IP = ip
		}
		if iface != "" {
			cur.Interface = iface
		}
		if flags != "0x0" && flags != "0" {
			cur.Active = true
		}
		dst[mac] = cur
	}
}

type ubusHostHint struct {
	Name    string   `json:"name"`
	IPAddrs []string `json:"ipaddrs"`
}

func mergeUbusHostHints(dst map[string]platform.DiscoveredHost, raw []byte) {
	var parsed map[string]ubusHostHint
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return
	}
	for macRaw, hint := range parsed {
		mac, err := config.NormalizeMAC(macRaw)
		if err != nil {
			continue
		}
		// Only enrich LAN hosts already discovered via DHCP leases or LAN bridge ARP,
		// preventing WAN neighbors from leaking into the per-device policy list.
		cur, known := dst[mac]
		if !known {
			continue
		}
		if cur.IP == "" && len(hint.IPAddrs) > 0 {
			cur.IP = strings.TrimSpace(hint.IPAddrs[0])
		}
		if name := strings.TrimSpace(hint.Name); name != "" {
			cur.Name = name
			if cur.Hostname == "" {
				cur.Hostname = name
			}
		}
		dst[mac] = cur
	}
}

func isLANHostInterface(iface string) bool {
	return strings.HasPrefix(iface, "br-") || strings.HasPrefix(iface, "br0") || strings.HasPrefix(iface, "lan")
}
