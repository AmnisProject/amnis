// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package openwrt

import (
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
)

var _ platform.RouterIdentity = Identity{}

// Identity identifies the OpenWrt target platform and its canonical path profile.
type Identity struct{}

// PlatformName returns the canonical platform identifier.
func (Identity) PlatformName() string { return "openwrt" }

// Paths returns the canonical OpenWrt filesystem path layout.
func (Identity) Paths() *platform.Paths { return platform.OpenWrtPaths() }

// NewNetstackManager wires OpenWrt's nftables sets and firewall with shared Linux Netlink
// LinkMonitor and PBRManagerImpl.
func NewNetstackManager(l *logger.Logger) netstack.Manager {
	return netstack.NewManagerWith(l, NewNFTSetManager(l), NewNFTFirewallManager(l))
}
