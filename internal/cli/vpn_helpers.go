// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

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

// ExtractRouteFlag extracts --route/-route (1..MaxRouteID) from args, returning remaining args.
func ExtractRouteFlag(args []string) (route uint32, rest []string, err error) {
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

// RejectUnknownFlags returns flag.ErrHelp on -h/--help or an error on any unexpected flag token.
func RejectUnknownFlags(args []string) error {
	for _, a := range args {
		if IsHelpFlag(a) {
			return flag.ErrHelp
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			return fmt.Errorf("unknown flag: %s", a)
		}
	}
	return nil
}

// ResolveStoredProfile matches profile directly or with a ".conf" suffix in store.
// When not found, it returns a descriptive error listing available stored profiles.
func ResolveStoredProfile(store *vpn.Store, raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", errors.New("profile name is required")
	}
	if store == nil {
		return "", fmt.Errorf("profile %q not found (VPN store unavailable)", name)
	}
	if _, err := store.Get(name); err == nil {
		return filepath.Base(name), nil
	}
	if filepath.Ext(name) == "" {
		withExt := name + ".conf"
		if _, err := store.Get(withExt); err == nil {
			return withExt, nil
		}
	}
	profiles, _ := store.List()
	if len(profiles) == 0 {
		return "", fmt.Errorf("profile %q not found in store (no profiles stored; run 'amnis vpn add <file.conf>')", name)
	}
	names := make([]string, 0, len(profiles))
	for _, p := range profiles {
		names = append(names, p.Name)
	}
	return "", fmt.Errorf("profile %q not found in store (available: %s)", name, strings.Join(names, ", "))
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
