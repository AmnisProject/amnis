// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package rci

import "context"

// KeeneticClient defines the active RCI contract for router discovery, DNS/IPv6 hardening,
// AmneziaWG 3.1+ native provisioning, and Split Wi-Fi segment setup.
type KeeneticClient interface {
	// Discovery & Identity
	GetVersion(ctx context.Context) (*ShowVersionResponse, error)
	GetInterfaces(ctx context.Context) ([]InterfaceStatus, error)
	GetInterfaceSnapshot(ctx context.Context) ([]InterfaceStatus, error)
	GetPolicies(ctx context.Context) ([]IPPolicyStatus, error)
	GetHotspotDevices(ctx context.Context) ([]HotspotDevice, error)

	// Interface & VPN Lifecycle
	EnsureInterface(ctx context.Context, config InterfaceConfig) error
	DeleteInterface(ctx context.Context, name string) error
	ProvisionSplitWiFiSegment(ctx context.Context, cfg SplitWiFiConfig) (string, error)

	// DNS & IPv6 Hardening
	ConfigureDoH(ctx context.Context, urls []string) error
	SetDNSOverride(ctx context.Context, enabled bool) error
	SetIPv6State(ctx context.Context, enabled bool) error
	DisableIPv6(ctx context.Context, iface string) error
	MuteInterfaceDNS(ctx context.Context, iface string) error
	RestoreInterfaceDNS(ctx context.Context, iface string, servers []string) error

	// Direct CLI & Persistence
	ExecuteRaw(ctx context.Context, command string) (string, error)
	Save(ctx context.Context) error
}
