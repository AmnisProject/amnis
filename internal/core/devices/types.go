// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package devices manages LAN client discovery, per-device routing policies,
// and the lock-free IP->MAC lookup cache used by the DNS micro-proxy.
package devices

import (
	"context"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
)

// HotspotHost is the platform-agnostic representation of a LAN client discovered via RCI.
type HotspotHost struct {
	MAC       string
	IP        string
	Name      string
	Hostname  string
	Interface string
	Active    bool
	RxBytes   int64
	TxBytes   int64
}

// DeviceInfo merges live LAN hotspot telemetry with Amnis per-device routing policy and VPN traffic.
type DeviceInfo struct {
	VPNRxBytes uint64 `json:"vpn_rx_bytes"`
	VPNTxBytes uint64 `json:"vpn_tx_bytes"`
	MAC        string `json:"mac"`
	IP         string `json:"ip,omitempty"`
	Name       string `json:"name"`
	Hostname   string `json:"hostname,omitempty"`
	Interface  string `json:"interface,omitempty"`
	Active     bool   `json:"active"`
	RxBytes    int64  `json:"rx_bytes"`
	TxBytes    int64  `json:"tx_bytes"`
	Mode       string `json:"mode"`
	RouteID    uint32 `json:"route_id"`
}

// TrafficStats holds cumulative VPN-only RX/TX bytes for a single LAN IP.
type TrafficStats struct {
	VPNRxBytes uint64
	VPNTxBytes uint64
}

// TrafficAccountant synchronizes and reads per-device VPN-only kernel byte counters.
type TrafficAccountant interface {
	SyncDeviceAccounting(ctx context.Context, clientIPs []string) error
	ReadDeviceAccounting(ctx context.Context) (map[string]TrafficStats, error)
}

// KernelRule describes a single non-default (direct or full_vpn) per-device mangle rule.
type KernelRule struct {
	MAC     string
	IP      string
	Mode    string
	RouteID uint32
	Fwmark  uint32
}

// HotspotSource retrieves current LAN devices from the router platform layer.
type HotspotSource interface {
	ListHotspotHosts(ctx context.Context) ([]HotspotHost, error)
}

// KernelApplier applies per-device mangle rules to the kernel firewall (xt_mac or ipset fallback).
type KernelApplier interface {
	ApplyDeviceRules(ctx context.Context, rules []KernelRule) (backend string, err error)
}

// PolicySnapshot summarizes all discovered LAN devices and the active kernel match backend.
type PolicySnapshot struct {
	Backend string       `json:"backend"`
	Devices []DeviceInfo `json:"devices"`
}

// NormalizeMode validates and normalizes user-supplied device routing mode strings.
func NormalizeMode(raw string) (string, bool) {
	switch raw {
	case "", "default", config.DeviceModeSplit:
		return config.DeviceModeSplit, true
	case "full", "vpn", config.DeviceModeFullVPN:
		return config.DeviceModeFullVPN, true
	case "bypass", config.DeviceModeDirect:
		return config.DeviceModeDirect, true
	default:
		return "", false
	}
}

func bestName(name, hostname, ip, mac string) string {
	for _, s := range []string{name, hostname, ip, mac} {
		if trimmed := strings.TrimSpace(s); trimmed != "" {
			return trimmed
		}
	}
	return mac
}
