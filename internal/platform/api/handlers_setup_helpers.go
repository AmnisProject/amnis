// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/platform"
)

type splitWiFiReq struct {
	Enabled    bool   `json:"enabled"`
	SSID       string `json:"ssid"`
	Password   string `json:"password"`
	SubnetCIDR string `json:"subnet_cidr"`
}

type setupDiscovery struct {
	Segments      []SetupSegment
	Profiles      []vpnProfileView
	HasPassword   bool
	CurrentBridge string
	CurrentRelay  string
	CurrentDNS    map[string]any
}

func (s *Server) collectSetupDiscovery(ctx context.Context) setupDiscovery {
	out := setupDiscovery{
		Segments: make([]SetupSegment, 0),
		Profiles: make([]vpnProfileView, 0),
	}

	var connections []config.ActiveConnection
	if s.deps.ConfigMgr != nil {
		if cfg := s.deps.ConfigMgr.Get(); cfg != nil {
			connections = cfg.Connections
			out.HasPassword = cfg.WebUI.PasswordHash != ""
			out.CurrentBridge = cfg.Network.AnchorInterface
			out.CurrentDNS = map[string]any{
				"disable_ipv6":   cfg.Network.DisableIPv6,
				"force_doh":      cfg.DNS.ForceDoH,
				"local_upstream": cfg.DNS.LocalUpstream,
			}
			for _, c := range cfg.Connections {
				if c.Enabled && c.Relay != nil && c.Relay.Enabled && c.Relay.Host != "" && c.Relay.Port > 0 {
					out.CurrentRelay = fmt.Sprintf("%s:%d", c.Relay.Host, c.Relay.Port)
					break
				}
			}
		}
	}

	activeByProfile := make(map[string]config.ActiveConnection, len(connections))
	for _, c := range connections {
		if c.Enabled {
			activeByProfile[c.Profile] = c
		}
	}

	if s.deps.VPNStore != nil {
		if list, err := s.deps.VPNStore.List(); err == nil {
			for _, meta := range list {
				v := vpnProfileView{
					Name:     meta.Name,
					Endpoint: meta.Endpoint,
					Source:   "store",
				}
				if c, ok := activeByProfile[meta.Name]; ok {
					v.Active = true
					v.RouteID = c.RouteID
					if c.Relay != nil {
						v.RelayOn = c.Relay.Enabled
						v.RelayHost = c.Relay.Host
						v.RelayPort = c.Relay.Port
					}
				}
				out.Profiles = append(out.Profiles, v)
			}
		}
	}

	if s.deps.Platform != nil {
		out.Segments = append(out.Segments, s.deps.Platform.ListLANSegments(ctx)...)
		tunnels := s.deps.Platform.ListSystemTunnels(ctx)
		for i := range tunnels {
			tun := &tunnels[i]
			ep := tun.Endpoint
			if ep == "" {
				ep = "SYSTEM"
			}
			v := vpnProfileView{
				Name:     tun.Name,
				Endpoint: ep,
				Source:   "system",
			}
			if c, ok := activeByProfile[tun.Name]; ok {
				v.Active = true
				v.RouteID = c.RouteID
				if c.Relay != nil {
					v.RelayOn = c.Relay.Enabled
					v.RelayHost = c.Relay.Host
					v.RelayPort = c.Relay.Port
				}
			}
			out.Profiles = append(out.Profiles, v)
		}
	}

	if len(out.Segments) == 0 {
		defBridge := platform.DefaultPaths().DefaultBridge
		if defBridge == "" {
			defBridge = "br0"
		}
		segID := defBridge
		if defBridge == "br0" {
			segID = "Bridge0"
		}
		out.Segments = append(out.Segments, SetupSegment{
			ID:          segID,
			Bridge:      defBridge,
			Description: "Main Home LAN",
		})
	}
	return out
}

func (s *Server) provisionSplitWiFi(ctx context.Context, req *splitWiFiReq) (string, error) {
	ssid := strings.TrimSpace(req.SSID)
	if len(ssid) < 1 || len(ssid) > 32 {
		return "", errors.New("split Wi-Fi SSID must be 1..32 characters")
	}
	if len(req.Password) < 8 || len(req.Password) > 63 {
		return "", errors.New("split Wi-Fi WPA2 password must be 8..63 characters")
	}
	cidr := strings.TrimSpace(req.SubnetCIDR)
	if cidr == "" {
		cidr = "192.168.22.1/24"
	}
	ip, ipnet, err := net.ParseCIDR(cidr)
	if err != nil || ip.To4() == nil || ip.Equal(ipnet.IP) {
		return "", errors.New("split Wi-Fi subnet must be a valid IPv4 gateway/mask (e.g. 192.168.22.1/24)")
	}
	if s.deps.Platform == nil {
		return "Bridge2", nil
	}
	br, err := s.deps.Platform.ProvisionSplitWiFi(ctx, SplitWiFiSpec{
		SSID:       ssid,
		Password:   req.Password,
		SubnetCIDR: cidr,
	})
	if err != nil {
		return "", fmt.Errorf("failed to provision Split Wi-Fi segment: %w", err)
	}
	if br == "" {
		return "Bridge2", nil
	}
	return br, nil
}
