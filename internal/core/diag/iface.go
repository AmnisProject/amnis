// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package diag

import (
	"context"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
)

// NativeTunnelResolver optionally resolves a connection's kernel interface (e.g. "nwg1")
// from platform metadata such as Keenetic RCI Amnis-Native-VPN:<id> interfaces.
// When authoritative is true and iface is empty, callers avoid falling back to unrelated nwg* devices.
type NativeTunnelResolver func(connID string) (iface string, authoritative bool)

var (
	tunnelResolverMu sync.RWMutex
	nativeResolver   NativeTunnelResolver

	pbrRouteReader = defaultReadPBRRouteTable
	netIfacesFn    = net.Interfaces
	netIfaceByName = net.InterfaceByName
)

// SetNativeTunnelResolver registers a platform-specific resolver for Amnis-owned native tunnels.
func SetNativeTunnelResolver(fn NativeTunnelResolver) {
	tunnelResolverMu.Lock()
	nativeResolver = fn
	tunnelResolverMu.Unlock()
}

func getNativeTunnelResolver() NativeTunnelResolver {
	tunnelResolverMu.RLock()
	fn := nativeResolver
	tunnelResolverMu.RUnlock()
	return fn
}

// DetectTunnelIface returns the primary active tunnel kernel interface name (e.g. "awg0", "nwg1").
func DetectTunnelIface(cfg *config.AmnisConfig) string {
	if cfg != nil {
		for i := range cfg.Connections {
			if !cfg.Connections[i].Enabled {
				continue
			}
			return DetectTunnelIfaceForConnection(&cfg.Connections[i])
		}
	}
	return scanFallbackTunnelIface(false)
}

// DetectTunnelIfaceForConnection resolves the Linux kernel netdev for a specific VPN connection
// preferring explicit config, live PBR table routing, and platform owner metadata before fallback scans.
func DetectTunnelIfaceForConnection(conn *config.ActiveConnection) string {
	if conn == nil {
		return scanFallbackTunnelIface(false)
	}
	if iface := normalizeKernelTunnelName(conn.Interface); iface != "" {
		return iface
	}
	if iface := normalizeKernelTunnelName(conn.Profile); iface != "" {
		return iface
	}

	pol := config.ResolveRoutePolicy(conn.RouteID)
	if dev := readPBRTableDev(pol.TableID); dev != "" {
		return dev
	}

	backend := strings.ToLower(strings.TrimSpace(conn.Backend))
	if backend == "userspace" {
		return scanUserspaceTunnelIface()
	}

	if resolver := getNativeTunnelResolver(); resolver != nil {
		if iface, authoritative := resolver(conn.ID); iface != "" {
			return iface
		} else if authoritative {
			if backend != "native" {
				if _, err := netIfaceByName("awg0"); err == nil {
					return "awg0"
				}
			}
			return ""
		}
	}

	return scanFallbackTunnelIface(backend == "native")
}

func scanUserspaceTunnelIface() string {
	if _, err := netIfaceByName("awg0"); err == nil {
		return "awg0"
	}
	ifaces, _ := netIfacesFn()
	for _, iface := range ifaces {
		if strings.HasPrefix(iface.Name, "awg") {
			return iface.Name
		}
	}
	return "awg0"
}

func scanFallbackTunnelIface(preferNative bool) string {
	if !preferNative {
		if _, err := netIfaceByName("awg0"); err == nil {
			return "awg0"
		}
	}
	ifaces, _ := netIfacesFn()
	for _, iface := range ifaces {
		if strings.HasPrefix(iface.Name, "awg") || strings.HasPrefix(iface.Name, "nwg") {
			return iface.Name
		}
	}
	if preferNative {
		return ""
	}
	return "awg0"
}

func defaultReadPBRRouteTable(tableID int) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ip", "route", "show", "table", strconv.Itoa(tableID)).Output()
	return string(out), err
}

func readPBRTableDev(tableID int) string {
	if tableID <= 0 {
		return ""
	}
	out, err := pbrRouteReader(tableID)
	if err != nil {
		return ""
	}
	return parseDefaultRouteDev(out)
}

func parseDefaultRouteDev(routeOut string) string {
	for raw := range strings.SplitSeq(routeOut, "\n") {
		fields := strings.Fields(raw)
		if len(fields) < 3 || fields[0] != "default" {
			continue
		}
		for i := 1; i+1 < len(fields); i++ {
			if fields[i] == "dev" {
				dev := strings.TrimSpace(fields[i+1])
				if dev != "" && dev != "lo" {
					return dev
				}
			}
		}
	}
	return ""
}

func normalizeKernelTunnelName(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if after, ok := strings.CutPrefix(s, "Wireguard"); ok && isDigitsOnly(after) {
		return "nwg" + after
	}
	for _, prefix := range []string{"nwg", "awg", "wg", "tun"} {
		if after, ok := strings.CutPrefix(s, prefix); ok && isDigitsOnly(after) {
			return s
		}
	}
	if _, err := netIfaceByName(s); err == nil {
		return s
	}
	return ""
}

func isDigitsOnly(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
