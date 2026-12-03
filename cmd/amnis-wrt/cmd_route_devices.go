package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/setup"
)

func runRoute(args []string, app *App) error {
	if len(args) > 0 && isHelpFlag(args[0]) {
		renderLines(
			"Usage: amnis route <list|add|del> [options]",
			"  list [--json]                          List site-to-site RFC1918 routes",
			"  add <cidr> [--route N] [--comment txt] Add a site-to-site subnet route",
			"  del <cidr>                             Remove a site-to-site subnet route",
		)
		return nil
	}
	cfg, mgr := app.config()
	if len(args) == 0 || args[0] == "list" || args[0] == "--json" {
		if hasFlag(args, "--json") {
			return writeJSON(os.Stdout, cfg.Network.SiteToSiteSubnets)
		}
		for _, r := range cfg.Network.SiteToSiteSubnets {
			renderLines(kvLine(r.CIDR, fmt.Sprintf("route=%d %s", r.RouteID, r.Comment)))
		}
		return nil
	}
	switch args[0] {
	case "add":
		if len(args) < 2 {
			return errors.New("usage: amnis route add <cidr> [--route N] [--comment txt]")
		}
		fs := flag.NewFlagSet("route add", flag.ContinueOnError)
		var routeID uint
		var comment string
		fs.UintVar(&routeID, "route", 1, "Route profile ID (1..16)")
		fs.StringVar(&comment, "comment", "", "Optional label")
		if err := fs.Parse(args[2:]); err != nil {
			return err
		}
		norm, err := config.NormalizeSubnetRoute(config.SubnetRoute{CIDR: args[1], RouteID: uint32(routeID), Comment: comment})
		if err != nil {
			return err
		}
		local := config.LocalInterfacePrefixes(setup.NormalizeBridgeName(cfg.Network.AnchorInterface))
		if err := config.CheckSubnetLockout(norm.CIDR, local); err != nil {
			return err
		}
		if err := mgr.Update(func(c *config.AmnisConfig) error {
			for i, r := range c.Network.SiteToSiteSubnets {
				if r.CIDR == norm.CIDR {
					c.Network.SiteToSiteSubnets[i] = norm
					return nil
				}
			}
			c.Network.SiteToSiteSubnets = append(c.Network.SiteToSiteSubnets, norm)
			return nil
		}); err != nil {
			return err
		}
		renderLines("  " + badgeOK(fmt.Sprintf("Added site-to-site route %s -> route=%d", norm.CIDR, norm.RouteID)))
		return nil

	case "del", "rm":
		if len(args) < 2 {
			return errors.New("usage: amnis route del <cidr>")
		}
		norm, err := config.NormalizeSubnetRoute(config.SubnetRoute{CIDR: args[1], RouteID: 1})
		if err != nil {
			return err
		}
		if err := mgr.Update(func(c *config.AmnisConfig) error {
			kept := make([]config.SubnetRoute, 0, len(c.Network.SiteToSiteSubnets))
			for _, r := range c.Network.SiteToSiteSubnets {
				if r.CIDR != norm.CIDR {
					kept = append(kept, r)
				}
			}
			c.Network.SiteToSiteSubnets = kept
			return nil
		}); err != nil {
			return err
		}
		renderLines("  " + badgeOK("Removed site-to-site route: "+norm.CIDR))
		return nil

	default:
		return fmt.Errorf("unknown route subcommand: %s", args[0])
	}
}

func runDevices(ctx context.Context, args []string, app *App) error {
	cfg, mgr := app.config()
	tracker := app.newDeviceTracker()
	if len(args) == 0 || args[0] == "list" || args[0] == "--json" {
		list, err := tracker.Refresh(ctx, cfg.Devices)
		if err != nil && len(list) == 0 {
			return err
		}
		if hasFlag(args, "--json") {
			return writeJSON(os.Stdout, list)
		}
		for i := range list {
			d := &list[i]
			renderLines(kvLine(d.MAC, fmt.Sprintf("%-15s %-12s %s", d.IP, d.Mode, d.Name)))
		}
		return nil
	}
	switch args[0] {
	case "set":
		if len(args) < 3 {
			return errors.New("usage: amnis devices set <mac> <split|full|direct> [--route N] [--name label]")
		}
		normMAC, err := config.NormalizeMAC(args[1])
		if err != nil {
			return err
		}
		mode := strings.ToLower(strings.TrimSpace(args[2]))
		if mode == "full" {
			mode = "full_vpn"
		}
		if mode != "split" && mode != "full_vpn" && mode != "direct" {
			return fmt.Errorf("devices set: invalid mode %q (expected split|full|direct)", args[2])
		}
		fs := flag.NewFlagSet("devices set", flag.ContinueOnError)
		var routeID uint
		var name string
		fs.UintVar(&routeID, "route", 1, "Route ID for full_vpn mode")
		fs.StringVar(&name, "name", "", "Optional device label")
		if err := fs.Parse(args[3:]); err != nil {
			return err
		}
		if err := mgr.Update(func(c *config.AmnisConfig) error {
			kept := make([]config.DevicePolicy, 0, len(c.Devices)+1)
			for _, d := range c.Devices {
				if m, mErr := config.NormalizeMAC(d.MAC); mErr == nil && m == normMAC {
					continue
				}
				kept = append(kept, d)
			}
			kept = append(kept, config.DevicePolicy{MAC: normMAC, Name: name, Mode: mode, RouteID: uint32(routeID)})
			c.Devices = kept
			return nil
		}); err != nil {
			return err
		}
		_ = tracker.SyncKernel(ctx, mgr.Get().Devices)
		renderLines("  " + badgeOK(fmt.Sprintf("Set device %s policy to %s", normMAC, mode)))
		return nil

	case "reset", "del", "rm":
		if len(args) < 2 {
			return errors.New("usage: amnis devices reset <mac>")
		}
		normMAC, err := config.NormalizeMAC(args[1])
		if err != nil {
			return err
		}
		if err := mgr.Update(func(c *config.AmnisConfig) error {
			kept := make([]config.DevicePolicy, 0, len(c.Devices))
			for _, d := range c.Devices {
				if m, mErr := config.NormalizeMAC(d.MAC); mErr == nil && m == normMAC {
					continue
				}
				kept = append(kept, d)
			}
			c.Devices = kept
			return nil
		}); err != nil {
			return err
		}
		_ = tracker.SyncKernel(ctx, mgr.Get().Devices)
		renderLines("  " + badgeOK("Reset device policy: "+normMAC))
		return nil

	default:
		return fmt.Errorf("unknown devices subcommand: %s", args[0])
	}
}
