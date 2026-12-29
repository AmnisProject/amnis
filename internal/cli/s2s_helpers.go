// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"context"
	"log/slog"
	"net/netip"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/setup"
	"github.com/AmnisProject/amnis/internal/core/supervisor"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
)

// ResolveRouteInterfaces returns a route_id -> active kernel netdev map (e.g. 1 -> "nwg1" or "awg0")
// from running VPN payloads in orchestrator, falling back to fallbackIface for route 1 when needed.
func ResolveRouteInterfaces(cfg *config.AmnisConfig, orchestrator *supervisor.Manager, fallbackIface string) map[uint32]string {
	routeByID := make(map[string]uint32)
	if cfg != nil {
		for _, conn := range cfg.Connections {
			if conn.Enabled {
				routeByID[conn.ID] = config.ResolveRoutePolicy(conn.RouteID).RouteID
			}
		}
	}

	out := make(map[uint32]string)
	type kernelIfaceProvider interface{ KernelInterface() string }
	if orchestrator != nil {
		for _, p := range orchestrator.Payloads() {
			kp, ok := p.(kernelIfaceProvider)
			if !ok {
				continue
			}
			iface := strings.TrimSpace(kp.KernelInterface())
			if iface == "" {
				continue
			}
			rid := routeByID[p.ID()]
			if rid == 0 {
				rid = 1
			}
			out[rid] = iface
		}
	}
	if len(out) == 0 {
		if fb := strings.TrimSpace(fallbackIface); fb != "" {
			out[1] = fb
		}
	}
	return out
}

// ApplySiteToSiteSubnetsWithIfaces filters unsafe LAN-overlapping CIDRs and applies both
// outbound AMNIS_S2S mangle rules and scoped inbound S2S FORWARD accept rules.
func ApplySiteToSiteSubnetsWithIfaces(
	ctx context.Context,
	cfg *config.AmnisConfig,
	netMgr netstack.Manager,
	localFn func(bridge string) []netip.Prefix,
	routeIfaces map[uint32]string,
	l *logger.Logger,
) {
	if cfg == nil || netMgr == nil {
		return
	}
	if localFn == nil {
		localFn = func(br string) []netip.Prefix {
			return config.LocalInterfacePrefixes(setup.NormalizeBridgeName(br))
		}
	}
	safe, skipped := config.FilterSafeSubnetRoutes(cfg.Network.SiteToSiteSubnets, localFn(cfg.Network.AnchorInterface))
	for _, s := range skipped {
		l.Warn("skipping unsafe site-to-site subnet (overlaps local LAN or invalid)",
			slog.String(logger.KeyOp, "firewall-apply"), slog.String("cidr", s.CIDR))
	}
	rules := make([]netstack.SubnetRule, 0, len(safe))
	for _, r := range safe {
		pol := config.ResolveRoutePolicy(r.RouteID)
		iface := routeIfaces[pol.RouteID]
		if iface == "" {
			iface = routeIfaces[1]
		}
		rules = append(rules, netstack.SubnetRule{
			CIDR:             r.CIDR,
			RouteID:          pol.RouteID,
			Fwmark:           pol.Fwmark,
			AllowInbound:     r.IsInboundAllowed(),
			AllowRouterInput: r.AllowRouterInput,
			Iface:            iface,
		})
	}
	if err := netMgr.Firewall().ApplySubnetRules(ctx, rules); err != nil {
		l.Warn("failed to apply site-to-site subnet rules", slog.Any(logger.KeyError, err))
	}
}

// ApplyRouteMangleRulesWithIfaces applies per-route fwmark mangle rules and site-to-site subnets.
func ApplyRouteMangleRulesWithIfaces(
	ctx context.Context,
	cfg *config.AmnisConfig,
	netMgr netstack.Manager,
	localFn func(bridge string) []netip.Prefix,
	routeIfaces map[uint32]string,
	l *logger.Logger,
) {
	for _, pol := range config.ActiveRoutePolicies(cfg) {
		if err := netMgr.Firewall().ApplyMangleRules(ctx, pol.Fwmark, pol.IPSetName); err != nil {
			l.Warn("failed to apply mangle rules", slog.String(logger.KeySet, pol.IPSetName), slog.Any(logger.KeyError, err))
		}
	}
	ApplySiteToSiteSubnetsWithIfaces(ctx, cfg, netMgr, localFn, routeIfaces, l)
}
