// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package openwrt

import (
	"context"
	"errors"
	"net"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/platform/api"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
)

var _ api.PlatformController = (*APIController)(nil)

// APIController implements api.PlatformController for OpenWrt routers without any Keenetic/RCI dependency.
type APIController struct {
	netMgr       netstack.Manager
	anchorBridge string
}

// NewAPIController constructs an OpenWrt platform controller for the shared Control API and WebUI.
func NewAPIController(netMgr netstack.Manager, anchorBridge string) *APIController {
	br := strings.TrimSpace(anchorBridge)
	if br == "" {
		br = DefaultBridge
	}
	return &APIController{
		netMgr:       netMgr,
		anchorBridge: br,
	}
}

// DeviceInfo reports OpenWrt board model, OS release, and active AWG 3.1+ execution mode.
func (c *APIController) DeviceInfo(_ context.Context) api.PlatformDeviceInfo {
	info := DetectSystemInfo()
	mode := "userspace-3.1"
	if info.HasKmodAWG {
		mode = "kmod-3.1"
	}
	return api.PlatformDeviceInfo{
		Platform:          "openwrt",
		Model:             info.Model,
		OSRelease:         info.OSRelease,
		NativeSupported:   false,
		SupportsSplitWiFi: false,
		AWGMode:           mode,
	}
}

// AuditReport returns the structured OpenWrt environment audit for the setup wizard.
func (c *APIController) AuditReport(_ context.Context) any {
	return DetectSystemInfo()
}

// ListLANSegments discovers active OpenWrt LAN bridges (br-lan, etc.).
func (c *APIController) ListLANSegments(_ context.Context) []api.SetupSegment {
	return discoverLANBridges()
}

// ListSystemTunnels lists existing kernel-level awg* interfaces on the OpenWrt host.
func (c *APIController) ListSystemTunnels(_ context.Context) []api.SystemTunnelInfo {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []api.SystemTunnelInfo
	for i := range ifaces {
		name := ifaces[i].Name
		if !strings.HasPrefix(name, "awg") {
			continue
		}
		out = append(out, api.SystemTunnelInfo{
			Name:      name,
			Endpoint:  "KERNEL/USERSPACE",
			Iface:     name,
			Address:   firstIPv4Addr(&ifaces[i]),
			MTU:       ifaces[i].MTU,
			Connected: (ifaces[i].Flags & net.FlagUp) != 0,
			RxBytes:   readSysNetCounter(name, "rx_bytes"),
			TxBytes:   readSysNetCounter(name, "tx_bytes"),
		})
	}
	return out
}

// ApplySystemRelay passes through relay config updates (applied on tunnel restart in userspace mode).
func (c *APIController) ApplySystemRelay(_ context.Context, _ string, _, next *config.RelayConfig) (*config.RelayConfig, error) {
	return next, nil
}

// ProvisionSplitWiFi is Keenetic-specific; on OpenWrt users create extra bridges via UCI/LuCI.
func (c *APIController) ProvisionSplitWiFi(_ context.Context, _ api.SplitWiFiSpec) (string, error) {
	return "", errors.New("split Wi-Fi auto-provisioning is Keenetic-only; configure an extra bridge in OpenWrt UCI/LuCI and select it")
}

// ApplyDNSPlatformSettings applies IPv6 lockdown on the anchor bridge via sysctl when requested.
func (c *APIController) ApplyDNSPlatformSettings(_ context.Context, disableIPv6, _ bool, _ string, _ []string) {
	if disableIPv6 && c.netMgr != nil && c.anchorBridge != "" {
		_ = c.netMgr.Network().DisableIPv6(c.anchorBridge)
	}
}
