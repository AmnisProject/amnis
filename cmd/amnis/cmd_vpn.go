// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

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
	"github.com/AmnisProject/amnis/internal/platform/keenetic/keeneticvpn"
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
			"  apply <profile> [--backend auto|native|userspace]     Activate an existing profile",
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
		return runVPNApply(args[1:], mgr)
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
			{ID: "default", Profile: filename, Backend: backend, RouteID: 1, Enabled: true, Relay: relay},
		}
		return nil
	}); err != nil {
		_ = store.Delete(filename)
		return err
	}
	restartIfDaemonRunning()
	msg := "Active AmneziaWG 3.1+ profile updated to: " + filename
	if backend != "" {
		msg += " [backend=" + backend + "]"
	}
	if relay != nil && relay.Enabled {
		msg += " (via relay " + relay.Endpoint() + ")"
	}
	return renderVPN("  " + tui.BadgeOK(msg))
}

func runVPNApply(args []string, mgr *config.Manager) error {
	backendRaw, rest, err := extractBackendFlag(args)
	if err != nil {
		return err
	}
	backend, err := normalizeBackendFlag(backendRaw)
	if err != nil {
		return err
	}
	if len(rest) < 1 {
		return errors.New("usage: amnis vpn apply <profile_name> [--backend auto|native|userspace]")
	}
	profile := rest[0]
	if err := mgr.Update(func(c *config.AmnisConfig) error {
		for i, conn := range c.Connections {
			if conn.Profile == profile {
				c.Connections[i].Enabled = true
				if backendRaw != "" {
					c.Connections[i].Backend = backend
				}
				return nil
			}
		}
		id := strings.TrimSuffix(profile, filepath.Ext(profile))
		nextRoute := uint32(1)
		if n := len(c.Connections) + 1; n > 1 && n <= int(config.MaxRouteID) {
			nextRoute = uint32(n)
		} else if len(c.Connections) >= int(config.MaxRouteID) {
			nextRoute = config.MaxRouteID
		}
		c.Connections = append(c.Connections, config.ActiveConnection{
			ID: id, Profile: profile, Interface: keeneticvpn.AmnisPrefix + id, Backend: backend,
			Enabled: true, RouteID: nextRoute,
		})
		return nil
	}); err != nil {
		return err
	}
	restartIfDaemonRunning()
	return renderVPN("  " + tui.BadgeOK("Activated VPN profile: "+profile))
}

func extractBackendFlag(args []string) (backend string, rest []string, err error) {
	rest = make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if args[i] == "--backend" || args[i] == "-backend" {
			if i+1 >= len(args) {
				return "", nil, errors.New("flag --backend requires auto|native|userspace")
			}
			i++
			backend = strings.TrimSpace(args[i])
			continue
		}
		if val, ok := strings.CutPrefix(args[i], "--backend="); ok {
			backend = strings.TrimSpace(val)
			continue
		}
		rest = append(rest, args[i])
	}
	return backend, rest, nil
}

func runVPNDel(args []string, mgr *config.Manager, store *vpn.Store) error {
	if len(args) < 1 {
		return errors.New("usage: amnis vpn del <profile_name>")
	}
	profile := args[0]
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
	if err := store.Delete(profile); err != nil {
		return err
	}
	restartIfDaemonRunning()
	return renderVPN("  " + tui.BadgeOK("Removed VPN profile: "+profile))
}

func parseVPNAddArgs(args []string) (id, source string, err error) {
	fs := flag.NewFlagSet("vpn add", flag.ContinueOnError)
	fs.StringVar(&id, "id", "", "Custom ID for the profile")

	var flagArgs []string
	for i := 0; i < len(args); i++ {
		if strings.HasPrefix(args[i], "-") {
			flagArgs = append(flagArgs, args[i])
			if (args[i] == "--id" || args[i] == "-id") && i+1 < len(args) {
				i++
				flagArgs = append(flagArgs, args[i])
			}
			continue
		}
		if source == "" {
			source = args[i]
		}
	}
	if err := fs.Parse(flagArgs); err != nil {
		return "", "", err
	}
	if source == "" {
		return "", "", errors.New("usage: amnis vpn add <source> [--id name]")
	}
	return id, source, nil
}

func filepathBase(path string) string {
	parts := strings.Split(strings.ReplaceAll(path, "\\", "/"), "/")
	base := parts[len(parts)-1]
	return strings.TrimSuffix(base, filepath.Ext(base))
}
