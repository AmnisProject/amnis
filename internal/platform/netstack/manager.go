// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package netstack

import (
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

// Netstack implements the Manager interface, providing a unified facade
// for Linux networking stack operations.
type Netstack struct {
	ipset    IPSetManager
	pbr      PBRManager
	net      NetworkManager
	firewall FirewallManager
}

// NewManager initializes the full network stack orchestrator with the default iptables firewall.
func NewManager(l *logger.Logger, ipset IPSetManager) *Netstack {
	return NewManagerWith(l, ipset, nil)
}

// NewManagerWith initializes the network stack orchestrator with custom IPSet and Firewall backends
// (for example, nftables sets and firewall on OpenWrt) while sharing Linux Netlink LinkMonitor and PBR.
func NewManagerWith(l *logger.Logger, ipset IPSetManager, fw FirewallManager) *Netstack {
	kernel := NewLinkMonitor(l)
	if fw == nil {
		fw = NewFirewallManager(l)
	}
	pbr := NewPBRManager(l, kernel, fw)

	return &Netstack{
		ipset:    ipset,
		pbr:      pbr,
		net:      kernel,
		firewall: fw,
	}
}

// --- Interface Getters ---

// IPSet returns the IPSet management component.
func (s *Netstack) IPSet() IPSetManager { return s.ipset }

// PBR returns the Policy-Based Routing management component.
func (s *Netstack) PBR() PBRManager { return s.pbr }

// Network returns the low-level kernel network management component.
func (s *Netstack) Network() NetworkManager { return s.net }

// Firewall returns the iptables orchestration component.
func (s *Netstack) Firewall() FirewallManager { return s.firewall }
