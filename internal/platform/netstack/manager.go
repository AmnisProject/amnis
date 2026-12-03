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

// NewManager initializes the full network stack orchestrator.
func NewManager(l *logger.Logger, ipset IPSetManager) *Netstack {
	// 1. Initialize low-level kernel manager
	kernel := NewLinkMonitor(l)

	// 2. Initialize firewall orchestrator
	fw := NewFirewallManager(l)

	// 3. Initialize high-level PBR orchestrator with kernel and firewall dependencies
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
