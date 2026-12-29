// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"errors"
	"flag"
	"fmt"
	"net/netip"
	"os"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/core/setup"
	"github.com/AmnisProject/amnis/internal/platform/termui"
)

// RunRoute manages explicit site-to-site IPv4 subnet routes (AMNIS_S2S) with LAN anti-lockout.
func RunRoute(
	args []string,
	cfg *config.AmnisConfig,
	mgr *config.Manager,
	localPrefixesFn func(bridge string) []netip.Prefix,
	onReload func(),
) error {
	if len(args) > 0 && IsHelpFlag(args[0]) {
		RenderLines(
			"Usage: amnis route <list|add|del> [options]",
			"  list [--json]                                                                  Show configured site-to-site subnet routes",
			"  add <cidr> [--route-id 1..16] [--no-inbound] [--allow-router] [--comment txt]  Route an RFC1918/IPv4 CIDR via VPN",
			"  del <cidr>                                                                     Remove a site-to-site subnet route",
		)
		return nil
	}
	if len(args) == 0 || args[0] == "list" || args[0] == "--json" {
		var routes []config.SubnetRoute
		if cfg != nil {
			routes = cfg.Network.SiteToSiteSubnets
		}
		if HasFlag(args, "--json") {
			if routes == nil {
				routes = []config.SubnetRoute{}
			}
			return WriteJSON(os.Stdout, routes)
		}
		return renderRouteTable(routes)
	}

	switch args[0] {
	case "add":
		return runRouteAdd(args[1:], cfg, mgr, localPrefixesFn, onReload)
	case "del", "rm":
		return runRouteDel(args[1:], mgr, onReload)
	default:
		return fmt.Errorf("unknown route command: %s (expected list|add|del)", args[0])
	}
}

func runRouteAdd(
	args []string,
	cfg *config.AmnisConfig,
	mgr *config.Manager,
	localPrefixesFn func(bridge string) []netip.Prefix,
	onReload func(),
) error {
	fs := flag.NewFlagSet("route add", flag.ContinueOnError)
	var routeID uint
	var comment string
	allowInbound := true
	noInbound := false
	allowRouter := false
	fs.UintVar(&routeID, "route-id", 1, "Target VPN policy route_id (1..16)")
	fs.UintVar(&routeID, "route", 1, "Alias for --route-id")
	fs.StringVar(&comment, "comment", "", "Optional human label")
	fs.BoolVar(&allowInbound, "inbound", true, "Permit inbound NEW connections from this subnet into LAN")
	fs.BoolVar(&noInbound, "no-inbound", false, "Outbound-only S2S (block inbound NEW connections from this subnet)")
	fs.BoolVar(&allowRouter, "allow-router", false, "Opt-in: permit inbound INPUT access from this subnet to the router itself (WebUI/SSH/DNS)")

	var rawCIDR string
	flagArgs := make([]string, 0, len(args))
	for i := range args {
		if !strings.HasPrefix(args[i], "-") && rawCIDR == "" {
			rawCIDR = args[i]
			continue
		}
		flagArgs = append(flagArgs, args[i])
	}
	if err := fs.Parse(flagArgs); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if rawCIDR == "" {
		rawCIDR = strings.TrimSpace(fs.Arg(0))
	}
	if rawCIDR == "" {
		return errors.New("usage: amnis route add <cidr> [--route-id 1..16] [--comment label]")
	}

	if noInbound {
		allowInbound = false
	}
	var inboundPtr *bool
	if !allowInbound {
		inboundPtr = new(false)
	}

	norm, err := config.NormalizeSubnetRoute(config.SubnetRoute{
		CIDR:             rawCIDR,
		RouteID:          uint32(routeID),
		Comment:          comment,
		AllowInbound:     inboundPtr,
		AllowRouterInput: allowRouter,
	})
	if err != nil {
		return err
	}

	anchor := platform.DefaultPaths().DefaultBridge
	if cfg != nil && cfg.Network.AnchorInterface != "" {
		anchor = cfg.Network.AnchorInterface
	}
	if localPrefixesFn == nil {
		localPrefixesFn = func(br string) []netip.Prefix {
			return config.LocalInterfacePrefixes(setup.NormalizeBridgeName(br))
		}
	}
	if err := config.CheckSubnetLockout(norm.CIDR, localPrefixesFn(anchor)); err != nil {
		return err
	}

	if err := mgr.Update(func(c *config.AmnisConfig) error {
		for _, existing := range c.Network.SiteToSiteSubnets {
			if existing.CIDR == norm.CIDR {
				return fmt.Errorf("subnet route %s already exists", norm.CIDR)
			}
		}
		c.Network.SiteToSiteSubnets = append(c.Network.SiteToSiteSubnets, norm)
		return nil
	}); err != nil {
		return err
	}
	callReload(onReload)
	pol := config.ResolveRoutePolicy(norm.RouteID)
	dir := "bidirectional"
	if !norm.IsInboundAllowed() {
		dir = "outbound-only"
	}
	if norm.AllowRouterInput {
		dir += "+router-input"
	}
	RenderLines("  " + termui.BadgeOK(fmt.Sprintf("Added site-to-site route %s -> route_id=%d (table %d, mark 0x%x, %s)",
		norm.CIDR, pol.RouteID, pol.TableID, pol.Fwmark, dir)))
	return nil
}

func runRouteDel(args []string, mgr *config.Manager, onReload func()) error {
	if err := RejectUnknownFlags(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			RenderLines("Usage: amnis route del <cidr>")
			return nil
		}
		return err
	}
	if len(args) < 1 {
		return errors.New("usage: amnis route del <cidr>")
	}
	norm, err := config.NormalizeSubnetRoute(config.SubnetRoute{CIDR: args[0], RouteID: 1})
	if err != nil {
		return err
	}
	removed := false
	if err := mgr.Update(func(c *config.AmnisConfig) error {
		kept := make([]config.SubnetRoute, 0, len(c.Network.SiteToSiteSubnets))
		for _, r := range c.Network.SiteToSiteSubnets {
			if r.CIDR == norm.CIDR {
				removed = true
				continue
			}
			kept = append(kept, r)
		}
		if !removed {
			return fmt.Errorf("subnet route %s not found", norm.CIDR)
		}
		c.Network.SiteToSiteSubnets = kept
		return nil
	}); err != nil {
		return err
	}
	callReload(onReload)
	RenderLines("  " + termui.BadgeOK("Removed site-to-site route "+norm.CIDR))
	return nil
}

func renderRouteTable(routes []config.SubnetRoute) error {
	lines := []string{termui.Section("", "SITE-TO-SITE SUBNET ROUTES (AMNIS_S2S)")}
	if len(routes) == 0 {
		lines = append(lines, "  "+termui.Gray("No site-to-site subnet routes configured (all RFC1918 traffic bypasses VPN)."))
		RenderLines(lines...)
		return nil
	}
	for _, r := range routes {
		pol := config.ResolveRoutePolicy(r.RouteID)
		dir := "bidirectional"
		if !r.IsInboundAllowed() {
			dir = "outbound-only"
		}
		if r.AllowRouterInput {
			dir += "+router-input"
		}
		label := fmt.Sprintf("route_id=%d · table=%d · mark=0x%x · %s", pol.RouteID, pol.TableID, pol.Fwmark, dir)
		if r.Comment != "" {
			label += " · " + r.Comment
		}
		lines = append(lines, termui.KV(r.CIDR, label))
	}
	RenderLines(lines...)
	return nil
}
