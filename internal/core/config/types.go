// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package config

import (
	"errors"
	"fmt"

	"github.com/AmnisProject/amnis/internal/core/platform"
)

// Canonical data-plane and security constants (Single Source of Truth).
const (
	// MaxConfigSize is the strict limit for any incoming configuration (1 MB).
	MaxConfigSize = 1 * 1024 * 1024

	// DefaultFwmark is the CONNMARK/fwmark value routed through PBR Table 100.
	DefaultFwmark uint32 = 0x64
	// DefaultFwmarkHex is the hexadecimal representation of DefaultFwmark for iptables.
	DefaultFwmarkHex = "0x64"
	// DefaultTableID is the Linux routing table ID dedicated to Amnis PBR.
	DefaultTableID = 100
	// DefaultPBRPriority is the ip rule priority preempting NDM policies.
	DefaultPBRPriority = 90
	// DefaultIPSetName is the kernel ipset populated by DNS snooping and ULM CIDR lists.
	DefaultIPSetName = "amnis_unlock"
	// DefaultListenPort is the loopback UDP/TCP port for Amnis DNS Bridge.
	DefaultListenPort = 9753
	// DefaultDNSMode is the built-in standalone DNS micro-proxy mode.
	DefaultDNSMode = "standalone"
)

// ErrConfigTooLarge is returned when the input configuration data exceeds MaxConfigSize.
var ErrConfigTooLarge = errors.New("config: input data exceeds 1MB limit")

// AmnisConfig represents the main configuration schema persisted via atomicfs.
type AmnisConfig struct {
	Version int `json:"version"`

	Network     NetworkConfig      `json:"network"`
	DNS         DNSConfig          `json:"dns"`
	ULM         ULMConfig          `json:"ulm"`
	Connections []ActiveConnection `json:"active_connections"`
	Payload     PayloadConfig      `json:"payload"`
	WebUI       WebUIConfig        `json:"webui,omitzero"`
	Devices     []DevicePolicy     `json:"devices,omitempty"`
}

// ActiveConnection links a stored AmneziaWG 3.1+ profile file to a router interface.
type ActiveConnection struct {
	ID        string          `json:"id"`
	Profile   string          `json:"profile"`
	Interface string          `json:"interface"`
	Backend   string          `json:"backend,omitempty"` // "" | "auto" | "native" | "userspace"
	RouteID   uint32          `json:"route_id"`
	Enabled   bool            `json:"enabled"`
	Relay     *RelayConfig    `json:"relay,omitempty"`
	Failover  *FailoverConfig `json:"failover,omitempty"`
}

// Validate performs structural and logical sanity checks.
func (c *AmnisConfig) Validate() error {
	if c == nil {
		return errors.New("config: nil configuration")
	}
	if c.Version < 1 {
		return fmt.Errorf("config: invalid version %d", c.Version)
	}
	if c.Network.AnchorInterface == "" {
		return errors.New("config: anchor_interface cannot be empty")
	}
	if c.DNS.ListenPort <= 0 || c.DNS.ListenPort > 65535 {
		return fmt.Errorf("config: invalid DNS port %d", c.DNS.ListenPort)
	}
	for _, conn := range c.Connections {
		if err := conn.Relay.Validate(); err != nil {
			return fmt.Errorf("config: connection %q: %w", conn.ID, err)
		}
		if err := conn.Failover.Validate(conn.Profile, conn.Relay); err != nil {
			return fmt.Errorf("config: connection %q: %w", conn.ID, err)
		}
	}
	if err := c.WebUI.Validate(); err != nil {
		return err
	}
	if err := ValidateDevicePolicies(c.Devices); err != nil {
		return err
	}
	if err := ValidateSubnetRoutes(c.Network.SiteToSiteSubnets); err != nil {
		return err
	}
	if err := ValidateSplitDNSZones(c.DNS.SplitZones); err != nil {
		return err
	}
	return nil
}

// Clone returns a deep copy of AmnisConfig safe for concurrent mutation.
func (c *AmnisConfig) Clone() *AmnisConfig {
	if c == nil {
		return nil
	}
	cp := *c

	if c.Network.BridgeDNSSnapshot != nil {
		cp.Network.BridgeDNSSnapshot = append([]string(nil), c.Network.BridgeDNSSnapshot...)
	}
	if c.Network.SiteToSiteSubnets != nil {
		cp.Network.SiteToSiteSubnets = make([]SubnetRoute, len(c.Network.SiteToSiteSubnets))
		for i, sub := range c.Network.SiteToSiteSubnets {
			if sub.AllowInbound != nil {
				sub.AllowInbound = new(*sub.AllowInbound)
			}
			cp.Network.SiteToSiteSubnets[i] = sub
		}
	}
	if c.DNS.Upstreams != nil {
		cp.DNS.Upstreams = append([]DoHServer(nil), c.DNS.Upstreams...)
	}
	if c.DNS.SplitZones != nil {
		cp.DNS.SplitZones = append([]SplitDNSZone(nil), c.DNS.SplitZones...)
	}
	if c.ULM.Providers != nil {
		cp.ULM.Providers = make([]ProviderConfig, len(c.ULM.Providers))
		for i, p := range c.ULM.Providers {
			if p.Tags != nil {
				p.Tags = append([]string(nil), p.Tags...)
			}
			cp.ULM.Providers[i] = p
		}
	}
	if c.Connections != nil {
		cp.Connections = make([]ActiveConnection, len(c.Connections))
		for i, conn := range c.Connections {
			if conn.Relay != nil {
				relayCopy := *conn.Relay
				conn.Relay = &relayCopy
			}
			if conn.Failover != nil {
				foCopy := *conn.Failover
				conn.Failover = &foCopy
			}
			cp.Connections[i] = conn
		}
	}
	if c.Devices != nil {
		cp.Devices = append([]DevicePolicy(nil), c.Devices...)
	}
	return &cp
}

// NetworkConfig defines parameters for the Ironclad Data Plane.
type NetworkConfig struct {
	AnchorInterface   string        `json:"anchor_interface"`
	DisableIPv6       bool          `json:"disable_ipv6"`
	BlockQUIC         bool          `json:"block_quic,omitempty"`
	BridgeDNSSnapshot []string      `json:"bridge_dns_snapshot,omitempty"`
	SiteToSiteSubnets []SubnetRoute `json:"site_to_site_subnets,omitempty"`
}

// DNSConfig defines the secure DNS orchestration layer.
type DNSConfig struct {
	Mode                   string         `json:"mode"`
	ForceDoH               bool           `json:"force_doh"`
	BuiltInDoH             bool           `json:"builtin_doh,omitempty"`
	AllowPlaintextFallback bool           `json:"allow_plaintext_fallback,omitempty"`
	LocalUpstream          string         `json:"local_upstream,omitempty"`
	Upstreams              []DoHServer    `json:"upstreams"`
	SplitZones             []SplitDNSZone `json:"split_zones,omitempty"`
	ListenPort             int            `json:"listen_port"`
}

// ULMConfig defines the Unlock List Manager layer.
type ULMConfig struct {
	CacheDir  string           `json:"cache_dir"`
	Providers []ProviderConfig `json:"providers"`
}

// ProviderConfig represents a single remote or local unlock list source.
type ProviderConfig struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	URL     string   `json:"url"`
	RouteID uint32   `json:"route_id"`
	Tags    []string `json:"tags"`
}

// DoHServer represents a trusted DNS-over-HTTPS upstream.
type DoHServer struct {
	Name string `json:"name"`
	Host string `json:"host"`
	URL  string `json:"url"`
}

// PayloadConfig defines storage paths for VPN profiles.
type PayloadConfig struct {
	VPNProfilesDir string `json:"vpn_profiles_dir"`
}

// DefaultDoHUpstreams returns the built-in trusted DoH resolvers used when ForceDoH is enabled.
func DefaultDoHUpstreams() []DoHServer {
	return []DoHServer{
		{Name: "Cloudflare", Host: "cloudflare-dns.com", URL: "https://1.1.1.1/dns-query"},
		{Name: "Google", Host: "dns.google", URL: "https://8.8.8.8/dns-query"},
		{Name: "Quad9", Host: "dns.quad9.net", URL: "https://9.9.9.9/dns-query"},
	}
}

// Default returns a pre-configured AmnisConfig with safe router defaults.
func Default() *AmnisConfig {
	p := platform.DefaultPaths()
	return &AmnisConfig{
		Version: 1,
		Network: NetworkConfig{
			AnchorInterface: p.DefaultBridge,
			DisableIPv6:     true,
		},
		DNS: DNSConfig{
			Mode:       DefaultDNSMode,
			ForceDoH:   true,
			Upstreams:  DefaultDoHUpstreams(),
			ListenPort: DefaultListenPort,
		},
		ULM: ULMConfig{
			CacheDir: p.CacheDir,
			Providers: []ProviderConfig{
				{
					ID:      "antifilter-community",
					Name:    "Community Anti-Filter List",
					URL:     "https://antifilter.download/list/domains.lst",
					RouteID: 1,
					Tags:    []string{"community", "ru"},
				},
			},
		},
		Connections: []ActiveConnection{},
		Payload: PayloadConfig{
			VPNProfilesDir: p.VPNProfilesDir,
		},
	}
}
