package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/platform/keenetic"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
	"github.com/AmnisProject/amnis/internal/platform/tui"
)

var localLANPrefixes = func(bridge string) []netip.Prefix {
	return config.LocalInterfacePrefixes(keenetic.NormalizeBridgeName(bridge))
}

// runRoute manages explicit site-to-site IPv4 subnet routes (AMNIS_S2S).
func runRoute(args []string, cfg *config.AmnisConfig, mgr *config.Manager) error {
	if len(args) > 0 && isHelpFlag(args[0]) {
		renderLines(
			"Usage: amnis route <list|add|del> [options]",
			"  list [--json]                                  Show configured site-to-site subnet routes",
			"  add <cidr> [--route-id 1..16] [--comment txt]  Route an RFC1918/IPv4 CIDR via VPN (with LAN anti-lockout)",
			"  del <cidr>                                     Remove a site-to-site subnet route",
		)
		return nil
	}
	if len(args) == 0 || args[0] == "list" || args[0] == "--json" {
		var routes []config.SubnetRoute
		if cfg != nil {
			routes = cfg.Network.SiteToSiteSubnets
		}
		if hasFlag(args, "--json") {
			if routes == nil {
				routes = []config.SubnetRoute{}
			}
			return writeJSON(os.Stdout, routes)
		}
		return renderRouteTable(routes)
	}

	switch args[0] {
	case "add":
		return runRouteAdd(args[1:], cfg, mgr)
	case "del", "rm":
		return runRouteDel(args[1:], mgr)
	default:
		return fmt.Errorf("unknown route command: %s (expected list|add|del)", args[0])
	}
}

func runRouteAdd(args []string, cfg *config.AmnisConfig, mgr *config.Manager) error {
	fs := flag.NewFlagSet("route add", flag.ContinueOnError)
	var routeID uint
	var comment string
	fs.UintVar(&routeID, "route-id", 1, "Target VPN policy route_id (1..16)")
	fs.StringVar(&comment, "comment", "", "Optional human label")

	var rawCIDR string
	flagArgs := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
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

	norm, err := config.NormalizeSubnetRoute(config.SubnetRoute{
		CIDR:    rawCIDR,
		RouteID: uint32(routeID),
		Comment: comment,
	})
	if err != nil {
		return err
	}

	anchor := "br0"
	if cfg != nil && cfg.Network.AnchorInterface != "" {
		anchor = cfg.Network.AnchorInterface
	}
	if err := config.CheckSubnetLockout(norm.CIDR, localLANPrefixes(anchor)); err != nil {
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
	restartIfDaemonRunning()
	pol := config.ResolveRoutePolicy(norm.RouteID)
	renderLines("  " + tui.BadgeOK(fmt.Sprintf("Added site-to-site route %s -> route_id=%d (table %d, mark 0x%x)",
		norm.CIDR, pol.RouteID, pol.TableID, pol.Fwmark)))
	return nil
}

func runRouteDel(args []string, mgr *config.Manager) error {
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
	restartIfDaemonRunning()
	renderLines("  " + tui.BadgeOK("Removed site-to-site route "+norm.CIDR))
	return nil
}

func renderRouteTable(routes []config.SubnetRoute) error {
	lines := []string{tui.Section("", "SITE-TO-SITE SUBNET ROUTES (AMNIS_S2S)")}
	if len(routes) == 0 {
		lines = append(lines, "  "+tui.Gray("No site-to-site subnet routes configured (all RFC1918 traffic bypasses VPN)."))
		renderLines(lines...)
		return nil
	}
	for _, r := range routes {
		pol := config.ResolveRoutePolicy(r.RouteID)
		label := fmt.Sprintf("route_id=%d · table=%d · mark=0x%x", pol.RouteID, pol.TableID, pol.Fwmark)
		if r.Comment != "" {
			label += " · " + r.Comment
		}
		lines = append(lines, tui.KV(r.CIDR, label))
	}
	renderLines(lines...)
	return nil
}

func applySiteToSiteSubnets(ctx context.Context, cfg *config.AmnisConfig, netMgr netstack.Manager, l *logger.Logger) {
	if cfg == nil || netMgr == nil {
		return
	}
	safe, skipped := config.FilterSafeSubnetRoutes(cfg.Network.SiteToSiteSubnets, localLANPrefixes(cfg.Network.AnchorInterface))
	for _, s := range skipped {
		l.Warn("skipping unsafe site-to-site subnet (overlaps local LAN or invalid)",
			slog.String(logger.KeyOp, "firewall-apply"),
			slog.String("cidr", s.CIDR))
	}
	rules := make([]netstack.SubnetRule, 0, len(safe))
	for _, r := range safe {
		pol := config.ResolveRoutePolicy(r.RouteID)
		rules = append(rules, netstack.SubnetRule{
			CIDR:    r.CIDR,
			RouteID: pol.RouteID,
			Fwmark:  pol.Fwmark,
		})
	}
	if err := netMgr.Firewall().ApplySubnetRules(ctx, rules); err != nil {
		l.Warn("failed to apply site-to-site subnet rules", slog.Any(logger.KeyError, err))
	}
}
