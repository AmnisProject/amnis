// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package diag

import (
	"net"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
)

// DetectTunnelIface returns the primary active tunnel kernel interface name (e.g. "awg0", "nwg0").
func DetectTunnelIface(cfg *config.AmnisConfig) string {
	if cfg != nil {
		for _, c := range cfg.Connections {
			if !c.Enabled {
				continue
			}
			if iface := normalizeKernelTunnelName(c.Interface); iface != "" {
				return iface
			}
			if iface := normalizeKernelTunnelName(c.Profile); iface != "" {
				return iface
			}
		}
	}
	if _, err := net.InterfaceByName("awg0"); err == nil {
		return "awg0"
	}
	ifaces, _ := net.Interfaces()
	for _, iface := range ifaces {
		if strings.HasPrefix(iface.Name, "awg") || strings.HasPrefix(iface.Name, "nwg") {
			return iface.Name
		}
	}
	return "awg0"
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
	if _, err := net.InterfaceByName(s); err == nil {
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
