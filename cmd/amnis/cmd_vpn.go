// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/AmnisProject/amnis/internal/cli"
	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/setup"
	"github.com/AmnisProject/amnis/internal/core/vpn"
	"github.com/AmnisProject/amnis/internal/platform/rci"
	"github.com/AmnisProject/amnis/internal/platform/tui"
)

// runVPN dispatches AmneziaWG 3.1+ profile management subcommands.
func runVPN(ctx context.Context, args []string, cfg *config.AmnisConfig, mgr *config.Manager, store *vpn.Store, client rci.KeeneticClient) error {
	if len(args) > 0 && isHelpFlag(args[0]) {
		renderLines(
			"Usage: amnis vpn <list|inspect|add|set|apply|del|relay|failover> [options]",
			"  list [--json]                                         List stored & system VPN profiles",
			"  inspect [profile] [--json]                            Show tunnel & AWG 3.1+ obfuscation params",
			"  add <source> [--id name]                              Import a profile into store",
			"  set <source> [--relay h:p] [--backend auto|native|userspace]  Import & activate primary profile",
			"  apply <profile> [--route N] [--backend auto|native|userspace] Activate an existing profile",
			"  del <profile_name>                                    Remove a profile and reload daemon",
			"  relay <status|set|on|off|clear> [--conn]              Manage cascade relay override",
			"  failover <status|set|on|off|clear>                    Manage multi-tunnel & relay auto-failover",
		)
		return nil
	}
	if len(args) == 0 || args[0] == "list" || args[0] == "--json" {
		if hasFlag(args, "--json") {
			localProfiles, _ := store.List()
			return writeJSON(os.Stdout, map[string]any{"profiles": localProfiles, "connections": cfg.Connections})
		}
		return renderVPN(vpnTableData{ctx: ctx, cfg: cfg, store: store, client: client})
	}

	switch args[0] {
	case "inspect", "show":
		return runVPNInspect(ctx, args[1:], cfg, store, client)
	case "add":
		return runVPNAdd(ctx, args[1:], store)
	case "set":
		return runVPNSet(ctx, args[1:], mgr, store)
	case "relay":
		return runVPNRelay(args[1:], mgr)
	case "failover":
		return runVPNFailover(args[1:], cfg, mgr)
	case "apply":
		return runVPNApply(ctx, args[1:], mgr, store, client)
	case "del", "rm":
		return runVPNDel(args[1:], mgr, store)
	default:
		return fmt.Errorf("unknown vpn command: %s (expected list|inspect|add|set|apply|del|relay|failover)", args[0])
	}
}

func runVPNAdd(ctx context.Context, args []string, store *vpn.Store) error {
	id, source, err := parseVPNAddArgs(args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if id == "" {
		id = filepathBase(source)
	}
	filename, err := store.AddFromSource(ctx, id, source)
	if err != nil {
		return err
	}
	return renderVPN("  " + tui.BadgeOK("Added profile: "+filename) + tui.Gray(" (run 'amnis vpn apply "+filename+"' to activate)"))
}

func runVPNSet(ctx context.Context, args []string, mgr *config.Manager, store *vpn.Store) error {
	if len(args) > 0 && isHelpFlag(args[0]) {
		renderLines("Usage: amnis vpn set <file.conf|vpn://...> [--relay host:port] [--backend auto|native|userspace]")
		return nil
	}
	backendRaw, rest, err := extractBackendFlag(args)
	if err != nil {
		return err
	}
	backend, err := normalizeBackendFlag(backendRaw)
	if err != nil {
		return err
	}
	source, relay, err := parseVPNSetArgs(rest)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			renderLines("Usage: amnis vpn set <file.conf|vpn://...> [--relay host:port] [--backend auto|native|userspace]")
			return nil
		}
		return err
	}
	filename, err := store.AddFromSource(ctx, "imported", source)
	if err != nil {
		return err
	}
	if relay == nil {
		relay = detectEmbeddedRelay(store, filename)
	}
	if err := mgr.Update(func(c *config.AmnisConfig) error {
		c.Connections = []config.ActiveConnection{
			{ID: "default", Profile: filename, Interface: setup.InferSystemTunnelIface(filename), Backend: backend, RouteID: 1, Enabled: true, Relay: relay},
		}
		return nil
	}); err != nil {
		_ = store.Delete(filename)
		return err
	}
	restartOrStartDaemon()
	msg := "Active AmneziaWG 3.1+ profile updated to: " + filename
	if backend != "" {
		msg += " [backend=" + backend + "]"
	}
	if relay != nil && relay.Enabled {
		msg += " (via relay " + relay.Endpoint() + ")"
	}
	return renderVPN("  " + tui.BadgeOK(msg))
}

func runVPNApply(ctx context.Context, args []string, mgr *config.Manager, store *vpn.Store, client rci.KeeneticClient) error {
	const usage = "usage: amnis vpn apply <profile_name|WireguardN> [--route N] [--backend auto|native|userspace]"
	backendRaw, rest, err := extractBackendFlag(args)
	if err != nil {
		return err
	}
	backend, err := normalizeBackendFlag(backendRaw)
	if err != nil {
		return err
	}
	routeID, rest, err := cli.ExtractRouteFlag(rest)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			renderLines(usage)
			return nil
		}
		return err
	}
	if flagErr := cli.RejectUnknownFlags(rest); flagErr != nil {
		if errors.Is(flagErr, flag.ErrHelp) {
			renderLines(usage)
			return nil
		}
		return flagErr
	}
	if len(rest) != 1 {
		return errors.New(usage)
	}
	profile, iface, err := resolveApplyTarget(ctx, rest[0], store, client)
	if err != nil {
		return err
	}
	if err := mgr.Update(func(c *config.AmnisConfig) error {
		for i, conn := range c.Connections {
			if conn.RouteID != routeID && conn.Profile != profile {
				continue
			}
			c.Connections[i].Profile = profile
			c.Connections[i].Interface = iface
			c.Connections[i].RouteID = routeID
			c.Connections[i].Enabled = true
			if backendRaw != "" {
				c.Connections[i].Backend = backend
			}
			return nil
		}
		id := "default"
		if routeID > 1 {
			id = fmt.Sprintf("vpn-route-%d", routeID)
		}
		c.Connections = append(c.Connections, config.ActiveConnection{
			ID: id, Profile: profile, Interface: iface, Backend: backend,
			Enabled: true, RouteID: routeID,
		})
		return nil
	}); err != nil {
		return err
	}
	restartOrStartDaemon()
	return renderVPN("  " + tui.BadgeOK("Activated VPN profile: "+profile))
}

func runVPNDel(args []string, mgr *config.Manager, store *vpn.Store) error {
	if err := cli.RejectUnknownFlags(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			renderLines("Usage: amnis vpn del <profile_name>")
			return nil
		}
		return err
	}
	if len(args) < 1 {
		return errors.New("usage: amnis vpn del <profile_name>")
	}
	profile := args[0]
	if resolved, err := cli.ResolveStoredProfile(store, profile); err == nil {
		profile = resolved
	}
	if err := store.Delete(profile); err != nil {
		return err
	}
	if err := mgr.Update(func(c *config.AmnisConfig) error {
		newConns := make([]config.ActiveConnection, 0, len(c.Connections))
		for _, conn := range c.Connections {
			if conn.Profile != profile {
				newConns = append(newConns, conn)
			}
		}
		c.Connections = newConns
		return nil
	}); err != nil {
		return err
	}
	restartIfDaemonRunning()
	return renderVPN("  " + tui.BadgeOK("Removed VPN profile: "+profile))
}
