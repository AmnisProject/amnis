// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/vpn"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/termui"
)

// RunVPNUserspace handles AWG 3.1+ profile management (list|inspect|add|set|apply|del|relay|failover)
// for platforms using userspace amneziawg-go (OpenWrt).
func RunVPNUserspace(ctx context.Context, args []string, cfg *config.AmnisConfig, mgr *config.Manager, store *vpn.Store, l *logger.Logger, onReload func()) error {
	if len(args) > 0 && IsHelpFlag(args[0]) {
		RenderLines(
			"Usage: amnis vpn <list|inspect|add|set|apply|del|relay|failover> [options]",
			"  list [--json]                             List stored AWG 3.1+ profiles & active tunnels",
			"  inspect [profile] [--json]                Inspect tunnel & AWG 3.1+ Mode A parameters",
			"  add <file.conf|vpn://...> [--id name]     Validate and import an AmneziaWG 3.1+ profile",
			"  set <source|profile> [--relay h:p] [--route N] Import/activate profile on route N (1..16)",
			"  apply <profile> [--route N]               Activate an existing stored profile on route N",
			"  del <profile>                             Remove a stored VPN profile",
			"  relay <set host:port|on|off|clear|status> Manage cascade relay",
			"  failover <status|set|on|off|clear>        Manage auto-failover policy",
		)
		return nil
	}
	if len(args) == 0 || args[0] == "list" || args[0] == "--json" {
		profiles, err := store.List()
		if err != nil {
			return err
		}
		if HasFlag(args, "--json") {
			return WriteJSON(os.Stdout, map[string]any{"profiles": profiles, "connections": cfg.Connections})
		}
		names := make([]string, 0, len(profiles))
		for _, p := range profiles {
			names = append(names, p.Name)
		}
		RenderLines(termui.KV("Stored Profiles", fmt.Sprintf("%v", names)))
		for _, c := range cfg.Connections {
			RenderLines(termui.KV(fmt.Sprintf("Route %d", c.RouteID), fmt.Sprintf("%s (enabled=%v)", c.Profile, c.Enabled)))
		}
		return nil
	}

	switch args[0] {
	case "inspect", "show":
		return runVPNUserspaceInspect(args[1:], cfg, store, l)
	case "add":
		return runVPNUserspaceAdd(ctx, args[1:], store)
	case "set":
		return runVPNUserspaceSet(ctx, args[1:], mgr, store, onReload)
	case "apply":
		return runVPNUserspaceApply(args[1:], mgr, store, onReload)
	case "del", "rm":
		return runVPNUserspaceDel(args[1:], mgr, store, onReload)
	case "relay":
		return RunVPNRelay(args[1:], mgr, onReload)
	case "failover":
		return RunVPNFailover(args[1:], cfg, mgr, onReload)
	default:
		return fmt.Errorf("unknown vpn subcommand: %s", args[0])
	}
}

func runVPNUserspaceAdd(ctx context.Context, args []string, store *vpn.Store) error {
	var id, source string
	for i := 0; i < len(args); i++ {
		if IsHelpFlag(args[i]) {
			RenderLines("Usage: amnis vpn add <file.conf|vpn://...> [--id name]")
			return nil
		}
		if (args[i] == "--id" || args[i] == "-id") && i+1 < len(args) {
			i++
			id = strings.TrimSpace(args[i])
			continue
		}
		if strings.HasPrefix(args[i], "-") && args[i] != "-" {
			return fmt.Errorf("unknown flag: %s", args[i])
		}
		if source == "" {
			source = args[i]
		} else if id == "" {
			id = strings.TrimSpace(args[i])
		}
	}
	if source == "" {
		return errors.New("usage: amnis vpn add <file.conf|vpn://...> [--id name]")
	}
	if id == "" {
		id = strings.TrimSuffix(filepath.Base(source), filepath.Ext(source))
		if strings.HasPrefix(source, "vpn://") || id == "" || id == "." || id == "/" {
			id = "imported"
		}
	}
	saved, err := store.AddFromSource(ctx, id, source)
	if err != nil {
		return err
	}
	RenderLines("  " + termui.BadgeOK("Imported AmneziaWG 3.1+ profile: "+saved))
	return nil
}

func runVPNUserspaceSet(ctx context.Context, args []string, mgr *config.Manager, store *vpn.Store, onReload func()) error {
	const usage = "Usage: amnis vpn set <file.conf|vpn://...|profile> [--relay host:port] [--route N]"
	routeID, rest, err := ExtractRouteFlag(args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			RenderLines(usage)
			return nil
		}
		return err
	}
	source, relay, err := ParseVPNSetArgs(rest)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			RenderLines(usage)
			return nil
		}
		return err
	}
	profile, storeErr := ResolveStoredProfile(store, source)
	if storeErr != nil {
		saved, addErr := store.AddFromSource(ctx, "imported", source)
		if addErr != nil {
			return addErr
		}
		profile = saved
	}
	if relay == nil {
		relay = DetectEmbeddedRelay(store, profile)
	}
	return activateUserspaceProfile(profile, routeID, relay, mgr, onReload)
}

func runVPNUserspaceApply(args []string, mgr *config.Manager, store *vpn.Store, onReload func()) error {
	const usage = "usage: amnis vpn apply <profile> [--route N]"
	routeID, rest, err := ExtractRouteFlag(args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			RenderLines(usage)
			return nil
		}
		return err
	}
	if flagErr := RejectUnknownFlags(rest); flagErr != nil {
		if errors.Is(flagErr, flag.ErrHelp) {
			RenderLines(usage)
			return nil
		}
		return flagErr
	}
	if len(rest) != 1 {
		return errors.New(usage)
	}
	profile, err := ResolveStoredProfile(store, rest[0])
	if err != nil {
		return fmt.Errorf("vpn apply: %w", err)
	}
	return activateUserspaceProfile(profile, routeID, nil, mgr, onReload)
}

func runVPNUserspaceDel(args []string, mgr *config.Manager, store *vpn.Store, onReload func()) error {
	if err := RejectUnknownFlags(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			RenderLines("Usage: amnis vpn del <profile>")
			return nil
		}
		return err
	}
	if len(args) < 1 {
		return errors.New("usage: amnis vpn del <profile>")
	}
	profile := args[0]
	if resolved, err := ResolveStoredProfile(store, profile); err == nil {
		profile = resolved
	}
	if err := store.Delete(profile); err != nil {
		return err
	}
	if mgr != nil {
		if err := mgr.Update(func(c *config.AmnisConfig) error {
			kept := make([]config.ActiveConnection, 0, len(c.Connections))
			for _, conn := range c.Connections {
				if conn.Profile != profile {
					kept = append(kept, conn)
				}
			}
			c.Connections = kept
			return nil
		}); err != nil {
			return err
		}
	}
	callReload(onReload)
	RenderLines("  " + termui.BadgeOK("Removed VPN profile: "+profile))
	return nil
}

func activateUserspaceProfile(profile string, routeID uint32, relay *config.RelayConfig, mgr *config.Manager, onReload func()) error {
	if err := mgr.Update(func(c *config.AmnisConfig) error {
		conn := config.ActiveConnection{
			ID: fmt.Sprintf("vpn-route-%d", routeID), Profile: profile,
			RouteID: routeID, Enabled: true, Backend: "userspace", Relay: relay,
		}
		for i := range c.Connections {
			if c.Connections[i].RouteID == routeID {
				if conn.Relay == nil {
					conn.Relay = c.Connections[i].Relay
				}
				conn.Failover = c.Connections[i].Failover
				c.Connections[i] = conn
				return nil
			}
		}
		c.Connections = append(c.Connections, conn)
		return nil
	}); err != nil {
		return err
	}
	callReload(onReload)
	RenderLines("  " + termui.BadgeOK(fmt.Sprintf("Activated VPN profile %s on route %d", profile, routeID)))
	return nil
}
