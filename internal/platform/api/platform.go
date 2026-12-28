// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"

	"github.com/AmnisProject/amnis/internal/core/config"
)

// PlatformDeviceInfo reports router hardware/OS metadata and native AWG capabilities.
type PlatformDeviceInfo struct {
	Platform          string
	Model             string
	OSRelease         string
	NativeSupported   bool
	SupportsSplitWiFi bool
	AWGMode           string
}

// SetupSegment describes a selectable LAN bridge/segment in the setup wizard.
type SetupSegment struct {
	ID          string `json:"id"`
	Bridge      string `json:"bridge"`
	Description string `json:"description"`
	Address     string `json:"address,omitempty"`
}

// SystemTunnelInfo describes a router-managed WireGuard/AmneziaWG interface
// (e.g. KeeneticOS Wireguard0/nwg0 or OpenWrt kmod-amneziawg).
type SystemTunnelInfo struct {
	Name             string
	Description      string
	Endpoint         string
	Iface            string
	Address          string
	MTU              int
	Keepalive        int
	PublicKey        string
	Connected        bool
	HandshakeAgeSec  int
	RxBytes          uint64
	TxBytes          uint64
	HeaderProtection bool
	DisableCookies   bool
	CPSCount         int
	ObfsParams       map[string]string
}

// SplitWiFiSpec holds validated Split Wi-Fi provisioning parameters.
type SplitWiFiSpec struct {
	SSID       string
	Password   string
	SubnetCIDR string
}

// PlatformController abstracts router-specific discovery and configuration hooks
// (Keenetic RCI vs OpenWrt ubus/sysinfo) so Control API and WebUI remain platform-neutral.
type PlatformController interface {
	DeviceInfo(ctx context.Context) PlatformDeviceInfo
	AuditReport(ctx context.Context) any
	ListLANSegments(ctx context.Context) []SetupSegment
	ListSystemTunnels(ctx context.Context) []SystemTunnelInfo
	ApplySystemRelay(ctx context.Context, profile string, prev, next *config.RelayConfig) (*config.RelayConfig, error)
	ProvisionSplitWiFi(ctx context.Context, spec SplitWiFiSpec) (string, error)
	ApplyDNSPlatformSettings(ctx context.Context, disableIPv6, forceDoH bool, localUpstream string, dohURLs []string)
}
