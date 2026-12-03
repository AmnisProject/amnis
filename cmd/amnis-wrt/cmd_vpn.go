package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/pkg/parsers"
)

func runVPN(args []string, app *App) error {
	if len(args) > 0 && isHelpFlag(args[0]) {
		renderLines(
			"Usage: amnis vpn <list|add|set|del|relay|failover> [options]",
			"  list [--json]                     List stored AWG 3.1+ profiles & active tunnels",
			"  add <file.conf> [name]            Validate and import an AmneziaWG 3.1+ profile",
			"  set <profile> [--route N]         Activate profile on route N (1..16)",
			"  del <profile>                     Remove a stored VPN profile",
			"  relay <set host:port|on|off|clear> Manage cascade relay on primary connection",
			"  failover <status|on|off|clear>    Manage auto-failover on primary connection",
		)
		return nil
	}
	cfg, mgr := app.config()
	store := app.vpnStoreInstance()
	if len(args) == 0 || args[0] == "list" || args[0] == "--json" {
		profiles, err := store.List()
		if err != nil {
			return err
		}
		if hasFlag(args, "--json") {
			return writeJSON(os.Stdout, map[string]any{"profiles": profiles, "connections": cfg.Connections})
		}
		names := make([]string, 0, len(profiles))
		for _, p := range profiles {
			names = append(names, p.Name)
		}
		renderLines(kvLine("Stored Profiles", fmt.Sprintf("%v", names)))
		for _, c := range cfg.Connections {
			renderLines(kvLine(fmt.Sprintf("Route %d", c.RouteID), fmt.Sprintf("%s (enabled=%v)", c.Profile, c.Enabled)))
		}
		return nil
	}

	switch args[0] {
	case "add":
		if len(args) < 2 {
			return errors.New("usage: amnis vpn add <file.conf> [name]")
		}
		raw, err := os.ReadFile(args[1])
		if err != nil {
			return fmt.Errorf("vpn add: read %s: %w", args[1], err)
		}
		if _, parseErr := parsers.Parse(string(raw), app.log.Logger); parseErr != nil {
			return fmt.Errorf("vpn add: invalid AWG 3.1+ profile: %w", parseErr)
		}
		name := filepath.Base(args[1])
		if len(args) >= 3 && strings.TrimSpace(args[2]) != "" {
			name = strings.TrimSpace(args[2])
		}
		saved, err := store.Add(name, raw)
		if err != nil {
			return err
		}
		renderLines("  " + badgeOK("Imported AmneziaWG 3.1+ profile: "+saved))
		return nil

	case "set":
		if len(args) < 2 {
			return errors.New("usage: amnis vpn set <profile> [--route N]")
		}
		profile := strings.TrimSpace(args[1])
		fs := flag.NewFlagSet("vpn set", flag.ContinueOnError)
		var routeID uint
		fs.UintVar(&routeID, "route", 1, "Route ID (1..16)")
		if err := fs.Parse(args[2:]); err != nil {
			return err
		}
		if routeID < 1 || routeID > uint(config.MaxRouteID) {
			return fmt.Errorf("vpn set: route must be 1..%d", config.MaxRouteID)
		}
		if err := mgr.Update(func(c *config.AmnisConfig) error {
			conn := config.ActiveConnection{
				ID: fmt.Sprintf("vpn-route-%d", routeID), Profile: profile,
				RouteID: uint32(routeID), Enabled: true, Backend: "userspace",
			}
			for i := range c.Connections {
				if c.Connections[i].RouteID == uint32(routeID) {
					conn.Relay = c.Connections[i].Relay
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
		renderLines("  " + badgeOK(fmt.Sprintf("Activated VPN profile %s on route %d", profile, routeID)))
		return nil

	case "del", "rm":
		if len(args) < 2 {
			return errors.New("usage: amnis vpn del <profile>")
		}
		if err := store.Delete(args[1]); err != nil {
			return err
		}
		renderLines("  " + badgeOK("Removed VPN profile: "+args[1]))
		return nil

	case "relay":
		return runVPNRelay(args[1:], mgr)

	case "failover":
		return runVPNFailover(args[1:], cfg, mgr)

	default:
		return fmt.Errorf("unknown vpn subcommand: %s", args[0])
	}
}

func runVPNRelay(args []string, mgr *config.Manager) error {
	if len(args) == 0 {
		return errors.New("usage: amnis vpn relay <set host:port|on|off|clear>")
	}
	return mgr.Update(func(c *config.AmnisConfig) error {
		if len(c.Connections) == 0 {
			return errors.New("no active VPN connection configured")
		}
		switch args[0] {
		case "set":
			if len(args) < 2 {
				return errors.New("usage: amnis vpn relay set <host:port>")
			}
			rel, err := config.ParseRelayEndpoint(args[1])
			if err != nil {
				return err
			}
			rel.Enabled = true
			c.Connections[0].Relay = rel
		case "on", "enable":
			if c.Connections[0].Relay == nil {
				return errors.New("relay endpoint not configured (run 'amnis vpn relay set host:port')")
			}
			c.Connections[0].Relay.Enabled = true
		case "off", "disable":
			if c.Connections[0].Relay != nil {
				c.Connections[0].Relay.Enabled = false
			}
		case "clear":
			c.Connections[0].Relay = nil
		default:
			return fmt.Errorf("unknown relay action: %s", args[0])
		}
		return nil
	})
}

func runVPNFailover(args []string, cfg *config.AmnisConfig, mgr *config.Manager) error {
	if len(args) == 0 || args[0] == "status" {
		var fo *config.FailoverConfig
		if len(cfg.Connections) > 0 {
			fo = cfg.Connections[0].Failover
		}
		if fo == nil {
			fo = &config.FailoverConfig{}
		}
		return writeJSON(os.Stdout, fo)
	}
	return mgr.Update(func(c *config.AmnisConfig) error {
		if len(c.Connections) == 0 {
			return errors.New("no active VPN connection configured")
		}
		switch args[0] {
		case "on", "enable":
			if c.Connections[0].Failover == nil {
				c.Connections[0].Failover = &config.FailoverConfig{Mode: config.FailoverModeRelayFallback}
			}
			c.Connections[0].Failover.Enabled = true
		case "off", "disable":
			if c.Connections[0].Failover != nil {
				c.Connections[0].Failover.Enabled = false
			}
		case "clear":
			c.Connections[0].Failover = nil
		default:
			return fmt.Errorf("unknown failover action: %s", args[0])
		}
		return nil
	})
}
