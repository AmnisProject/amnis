// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"net/http"
	"net/netip"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/core/setup"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
)

var apiLocalLANPrefixes = func(bridge string) []netip.Prefix {
	return config.LocalInterfacePrefixes(setup.NormalizeBridgeName(bridge))
}

func (s *Server) handleSubnetsGet(w http.ResponseWriter, _ *http.Request) {
	if s.deps.ConfigMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "config manager unavailable")
		return
	}
	cfg := s.deps.ConfigMgr.Get()
	if cfg == nil {
		cfg = config.Default()
	}
	subnets := cfg.Network.SiteToSiteSubnets
	if subnets == nil {
		subnets = []config.SubnetRoute{}
	}
	local := apiLocalLANPrefixes(cfg.Network.AnchorInterface)
	localCIDRs := make([]string, 0, len(local))
	for _, p := range local {
		localCIDRs = append(localCIDRs, p.String())
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"subnets":         subnets,
		"local_lan_cidrs": localCIDRs,
	})
}

func (s *Server) handleSubnetsPut(w http.ResponseWriter, r *http.Request) {
	if s.deps.ConfigMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "config manager unavailable")
		return
	}
	var req struct {
		Subnets []config.SubnetRoute `json:"subnets"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	anchor := platform.DefaultPaths().DefaultBridge
	if cur := s.deps.ConfigMgr.Get(); cur != nil && cur.Network.AnchorInterface != "" {
		anchor = cur.Network.AnchorInterface
	}
	local := apiLocalLANPrefixes(anchor)

	normalized := make([]config.SubnetRoute, 0, len(req.Subnets))
	seen := make(map[string]struct{}, len(req.Subnets))
	for _, raw := range req.Subnets {
		norm, err := config.NormalizeSubnetRoute(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if _, dup := seen[norm.CIDR]; dup {
			writeError(w, http.StatusBadRequest, "duplicate subnet route: "+norm.CIDR)
			return
		}
		if err := config.CheckSubnetLockout(norm.CIDR, local); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		seen[norm.CIDR] = struct{}{}
		normalized = append(normalized, norm)
	}

	if err := s.deps.ConfigMgr.Update(func(c *config.AmnisConfig) error {
		c.Network.SiteToSiteSubnets = normalized
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	hotApplied := false
	if s.deps.NetMgr != nil {
		var routeIfaces map[uint32]string
		if s.deps.RouteIfaces != nil {
			routeIfaces = s.deps.RouteIfaces()
		}
		rules := make([]netstack.SubnetRule, 0, len(normalized))
		for _, sub := range normalized {
			pol := config.ResolveRoutePolicy(sub.RouteID)
			iface := routeIfaces[pol.RouteID]
			if iface == "" {
				iface = routeIfaces[1]
			}
			rules = append(rules, netstack.SubnetRule{
				CIDR:             sub.CIDR,
				RouteID:          pol.RouteID,
				Fwmark:           pol.Fwmark,
				AllowInbound:     sub.IsInboundAllowed(),
				AllowRouterInput: sub.AllowRouterInput,
				Iface:            iface,
			})
		}
		if err := s.deps.NetMgr.Firewall().ApplySubnetRules(r.Context(), rules); err == nil {
			hotApplied = true
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"subnets":     normalized,
		"hot_applied": hotApplied,
	})
}
