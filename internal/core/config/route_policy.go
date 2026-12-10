// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package config

import (
	"fmt"
	"sort"
)

// MaxRouteID bounds multi-profile policy routing within Linux Kernel 4.9 safe ranges:
// table IDs 100..115 (< 255), fwmarks 0x64..0x73 (within 0xff mask), priorities 90..105.
const MaxRouteID uint32 = 16

// RoutePolicy holds the deterministic kernel data-plane parameters for a given RouteID.
type RoutePolicy struct {
	RouteID   uint32
	TableID   int
	Fwmark    uint32
	Priority  int
	IPSetName string
}

// ResolveRoutePolicy maps a logical RouteID (1..MaxRouteID) to its dedicated Linux routing
// table, fwmark, ip rule priority, and kernel IPSet name. RouteID <= 1 maps to the canonical
// default policy (table 100, fwmark 0x64, priority 90, ipset amnis_unlock).
func ResolveRoutePolicy(routeID uint32) RoutePolicy {
	if routeID <= 1 {
		return RoutePolicy{
			RouteID:   1,
			TableID:   DefaultTableID,
			Fwmark:    DefaultFwmark,
			Priority:  DefaultPBRPriority,
			IPSetName: DefaultIPSetName,
		}
	}
	if routeID > MaxRouteID {
		routeID = MaxRouteID
	}
	offset := int(routeID - 1)
	return RoutePolicy{
		RouteID:   routeID,
		TableID:   DefaultTableID + offset,
		Fwmark:    DefaultFwmark + (routeID - 1),
		Priority:  DefaultPBRPriority + offset,
		IPSetName: fmt.Sprintf("%s_%d", DefaultIPSetName, routeID),
	}
}

// ActiveRoutePolicies returns the deduplicated, sorted list of RoutePolicies referenced by
// enabled connections and ULM providers in cfg, always including the default route (ID 1).
func ActiveRoutePolicies(cfg *AmnisConfig) []RoutePolicy {
	seen := map[uint32]struct{}{1: {}}
	if cfg != nil {
		for _, conn := range cfg.Connections {
			if conn.Enabled && conn.RouteID > 1 {
				seen[ResolveRoutePolicy(conn.RouteID).RouteID] = struct{}{}
			}
		}
		for _, p := range cfg.ULM.Providers {
			if p.RouteID > 1 {
				seen[ResolveRoutePolicy(p.RouteID).RouteID] = struct{}{}
			}
		}
		for _, dev := range cfg.Devices {
			if dev.Mode == DeviceModeFullVPN && dev.RouteID > 1 {
				seen[ResolveRoutePolicy(dev.RouteID).RouteID] = struct{}{}
			}
		}
		for _, sub := range cfg.Network.SiteToSiteSubnets {
			if sub.RouteID > 1 {
				seen[ResolveRoutePolicy(sub.RouteID).RouteID] = struct{}{}
			}
		}
	}

	ids := make([]uint32, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })

	policies := make([]RoutePolicy, 0, len(ids))
	for _, id := range ids {
		policies = append(policies, ResolveRoutePolicy(id))
	}
	return policies
}
