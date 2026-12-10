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
	"github.com/AmnisProject/amnis/pkg/parsers"
)

// RunVPNUserspace handles AWG 3.1+ profile management (list|inspect|add|set|apply|del|relay|failover)
// for platforms using userspace amneziawg-go (OpenWrt).
func RunVPNUserspace(
	ctx context.Context,
	args []string,
	cfg *config.AmnisConfig,
	mgr *config.Manager,
	store *vpn.Store,
	l *logger.Logger,
	onReload func(),
) error {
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
		if len(args) < 2 {
			return errors.New("usage: amnis vpn del <profile>")
		}
		if err := store.Delete(args[1]); err != nil {
			return err
		}
		RenderLines("  " + termui.BadgeOK("Removed VPN profile: "+args[1]))
		return nil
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
		if (args[i] == "--id" || args[i] == "-id") && i+1 < len(args) {
			i++
			id = strings.TrimSpace(args[i])
			continue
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
	routeID, rest, err := extractRouteFlag(args)
	if err != nil {
		return err
	}
	source, relay, err := ParseVPNSetArgs(rest)
	if err != nil {
		return err
	}
	profile := source
	if _, getErr := store.Get(profile); getErr != nil {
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
	routeID, rest, err := extractRouteFlag(args)
	if err != nil {
		return err
	}
	if len(rest) < 1 {
		return errors.New("usage: amnis vpn apply <profile> [--route N]")
	}
	profile := strings.TrimSpace(rest[0])
	if _, err := store.Get(profile); err != nil {
		return fmt.Errorf("vpn apply: profile %q not found in store: %w", profile, err)
	}
	return activateUserspaceProfile(profile, routeID, nil, mgr, onReload)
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

func runVPNUserspaceInspect(args []string, cfg *config.AmnisConfig, store *vpn.Store, l *logger.Logger) error {
	wantJSON := HasFlag(args, "--json")
	var target string
	for _, a := range args {
		if !strings.HasPrefix(a, "-") && target == "" {
			target = a
		}
	}
	if target == "" && cfg != nil && len(cfg.Connections) > 0 {
		target = cfg.Connections[0].Profile
	}
	if target == "" {
		return errors.New("vpn inspect: no active profile configured (specify a profile filename)")
	}
	raw, err := store.Get(target)
	if err != nil {
		return fmt.Errorf("vpn inspect: %w", err)
	}
	parsed, err := parsers.Parse(string(raw), l.Logger)
	if err != nil {
		return fmt.Errorf("vpn inspect: parse %s: %w", target, err)
	}
	if wantJSON {
		return WriteJSON(os.Stdout, map[string]any{
			"profile": target, "protocol": parsed.Protocol, "endpoint": parsed.Endpoint,
			"address": parsed.Address, "mtu": parsed.MTU, "keepalive": parsed.PersistentKeepalive,
		})
	}
	RenderLines(
		termui.Section("", "AMNEZIAWG 3.1+ PROFILE INSPECT"),
		termui.KV("Profile", termui.Bold(target)),
		termui.KV("Protocol", termui.BoldCyan(string(parsed.Protocol))),
		termui.KV("Endpoint", parsed.Endpoint),
		termui.KV("Address", strings.Join(parsed.Address, ", ")),
		termui.KV("MTU / Keepalive", fmt.Sprintf("%d / %ds", parsed.MTU, parsed.PersistentKeepalive)), "",
	)
	return nil
}

func extractRouteFlag(args []string) (route uint32, rest []string, err error) {
	routeID := uint(1)
	rest = make([]string, 0, len(args))
	var flagArgs []string
	for i := 0; i < len(args); i++ {
		switch {
		case (args[i] == "--route" || args[i] == "-route") && i+1 < len(args):
			flagArgs = append(flagArgs, args[i], args[i+1])
			i++
		case args[i] == "--route" || args[i] == "-route":
			return 0, nil, errors.New("flag --route requires a value (1..16)")
		case strings.HasPrefix(args[i], "--route="):
			flagArgs = append(flagArgs, args[i])
		default:
			rest = append(rest, args[i])
		}
	}
	fs := flag.NewFlagSet("route-flag", flag.ContinueOnError)
	fs.UintVar(&routeID, "route", 1, "Route ID")
	if parseErr := fs.Parse(flagArgs); parseErr != nil {
		return 0, nil, parseErr
	}
	if routeID < 1 || routeID > uint(config.MaxRouteID) {
		return 0, nil, fmt.Errorf("vpn: route must be 1..%d", config.MaxRouteID)
	}
	return uint32(routeID), rest, nil
}
