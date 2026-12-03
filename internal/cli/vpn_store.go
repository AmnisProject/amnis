package cli

import (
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

// RunVPNUserspace handles AWG 3.1+ profile management (list|add|set|del|relay|failover)
// for platforms using userspace amneziawg-go (OpenWrt).
func RunVPNUserspace(
	args []string,
	cfg *config.AmnisConfig,
	mgr *config.Manager,
	store *vpn.Store,
	l *logger.Logger,
	onReload func(),
) error {
	if len(args) > 0 && IsHelpFlag(args[0]) {
		RenderLines(
			"Usage: amnis vpn <list|add|set|del|relay|failover> [options]",
			"  list [--json]                     List stored AWG 3.1+ profiles & active tunnels",
			"  add <file.conf> [name]            Validate and import an AmneziaWG 3.1+ profile",
			"  set <profile> [--route N]         Activate profile on route N (1..16)",
			"  del <profile>                     Remove a stored VPN profile",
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
	case "add":
		if len(args) < 2 {
			return errors.New("usage: amnis vpn add <file.conf> [name]")
		}
		raw, err := os.ReadFile(args[1])
		if err != nil {
			return fmt.Errorf("vpn add: read %s: %w", args[1], err)
		}
		if _, parseErr := parsers.Parse(string(raw), l.Logger); parseErr != nil {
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
		RenderLines("  " + termui.BadgeOK("Imported AmneziaWG 3.1+ profile: "+saved))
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
		callReload(onReload)
		RenderLines("  " + termui.BadgeOK(fmt.Sprintf("Activated VPN profile %s on route %d", profile, routeID)))
		return nil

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
