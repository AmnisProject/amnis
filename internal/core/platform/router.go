// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package platform

import "context"

// DiscoveredHost is a platform-neutral representation of a LAN client discovered
// via Keenetic RCI (show ip hotspot) or OpenWrt (ubus/DHCP leases).
type DiscoveredHost struct {
	MAC       string
	IP        string
	Name      string
	Hostname  string
	Interface string
	Active    bool
	RxBytes   uint64
	TxBytes   uint64
}

// DNSInterceptor installs and removes the router-level :53 -> Amnis DNS redirect hook.
type DNSInterceptor interface {
	InstallHook(ctx context.Context, bridge string, listenPort int) error
	RemoveHook(ctx context.Context) error
}

// HostDiscovery enumerates LAN clients currently known to the router.
type HostDiscovery interface {
	ListHosts(ctx context.Context) ([]DiscoveredHost, error)
}

// ServiceLifecycle controls the platform init script or service manager (S96amnis / procd).
type ServiceLifecycle interface {
	Restart(ctx context.Context) error
	IsInstalled() bool
	InitPath() string
}

// RouterIdentity identifies the active target platform and its canonical path profile.
type RouterIdentity interface {
	PlatformName() string
	Paths() *Paths
}
