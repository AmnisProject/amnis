// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package netstack provides a unified facade for Linux networking stack operations.
package netstack

import "context"

// Manager acts as a unified facade for Linux networking stack operations.
type Manager interface {
	IPSet() IPSetManager
	PBR() PBRManager
	Network() NetworkManager
	Firewall() FirewallManager
}

// NetworkManager defines the contract for kernel-level interface, rule, and route operations.
type NetworkManager interface {
	WaitInterface(ctx context.Context, name string) error
	ConfigureInterface(name, cidr string, mtu int) error
	DisableIPv6(iface string) error
	AddRule(cfg RuleConfig) error
	DeleteRule(cfg RuleConfig) error
	AddRoute(cfg RouteConfig) error
	DeleteRoute(cfg RouteConfig) error
	ListRules() ([]RuleConfig, error)
}

// IPSetManager defines the contract for managing Linux IPSet tables via Netlink.
type IPSetManager interface {
	Create(ctx context.Context, name, setType string) error
	Destroy(ctx context.Context, name string) error
	Add(ctx context.Context, name, entry string) error
	Delete(ctx context.Context, name, entry string) error
	AddBatch(ctx context.Context, name string, entries []string) error
	Flush(ctx context.Context, name string) error
	List(ctx context.Context, name string) ([]string, error)
	Exists(ctx context.Context, name string) (bool, error)
}

// DeviceRule describes a per-device mangle override (direct bypass or full VPN).
type DeviceRule struct {
	MAC     string
	IP      string
	Mode    string // "direct" | "full_vpn"
	RouteID uint32
	Fwmark  uint32
}

// DeviceTraffic holds cumulative VPN-only byte counters for a single LAN IP.
type DeviceTraffic struct {
	VPNRxBytes uint64
	VPNTxBytes uint64
}

// SubnetRule describes an explicit IPv4 CIDR routed through a VPN policy table
// before the global RFC1918 LAN bypass rules in AMNIS_MANGLE, with optional
// scoped inbound FORWARD acceptance into the LAN bridge and opt-in INPUT acceptance to the router.
type SubnetRule struct {
	CIDR             string
	RouteID          uint32
	Fwmark           uint32
	AllowInbound     bool
	AllowRouterInput bool
	Iface            string
}

// FirewallManager defines the contract for iptables mangle/NAT/FORWARD orchestration.
type FirewallManager interface {
	SetAnchorBridge(bridge string)
	ApplyMangleRules(ctx context.Context, mark uint32, ipsetName string) error
	ApplySubnetRules(ctx context.Context, rules []SubnetRule) error
	ApplyDeviceRules(ctx context.Context, ipset IPSetManager, rules []DeviceRule) (string, error)
	SyncDeviceAccounting(ctx context.Context, vpnIface string, clientIPs []string) error
	ReadDeviceAccounting(ctx context.Context) (map[string]DeviceTraffic, error)
	SetBlockQUIC(ctx context.Context, enabled bool) error
	EnableMasquerade(ctx context.Context, outIface string) error
	Cleanup(ctx context.Context) error
}

// PBRManager defines the contract for the Ironclad PBR Orchestrator.
type PBRManager interface {
	Apply(ctx context.Context, cfg PBRConfig) error
	Cleanup(ctx context.Context) error
	Status(ctx context.Context) (PBRStatus, error)
}

// PBRConfig defines parameters for the Ironclad PBR Orchestration.
// Canonical defaults: Table=100, Mark=0x64, Priority=90, IPSet="amnis_unlock".
type PBRConfig struct {
	TableID   int
	Fwmark    uint32
	Priority  int
	Interface string
	IPSetName string
}

// PBRStatus represents the operational state of the PBR engine.
type PBRStatus struct {
	IsActive   bool
	TableID    int
	Fwmark     uint32
	Interface  string
	RulesCount int
}

// RuleConfig defines parameters for a Linux ip rule.
type RuleConfig struct {
	Mark     uint32
	Mask     uint32
	Table    int
	Priority int
	Type     int
}

// RouteType defines the behavior of a network route.
type RouteType int

const (
	// RouteUnicast is a standard route via an interface.
	RouteUnicast RouteType = iota
	// RouteProhibit drops traffic and sends ICMP "Communication Prohibited".
	RouteProhibit
	// RouteBlackhole silently drops traffic.
	RouteBlackhole
)

// RouteConfig defines parameters for a static route in a specific routing table.
type RouteConfig struct {
	IfaceName string
	Table     int
	Default   bool
	Type      RouteType
	Metric    int
}
