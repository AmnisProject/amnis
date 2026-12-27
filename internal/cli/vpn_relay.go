// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"errors"
	"flag"
	"fmt"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/vpn"
	"github.com/AmnisProject/amnis/pkg/parsers"
)

const vpnRelayUsage = "usage: amnis vpn relay <set <host:port> | on | off | clear | status> [--conn <id>]"

// RunVPNRelay manages Cascade Relay settings on active VPN connections.
func RunVPNRelay(args []string, mgr *config.Manager, onReload func()) error {
	if len(args) > 0 && IsHelpFlag(args[0]) {
		RenderLines(vpnRelayUsage)
		return nil
	}
	if len(args) == 0 || args[0] == "status" {
		return renderVPNRelayStatus(mgr.Get())
	}

	sub := strings.ToLower(strings.TrimSpace(args[0]))
	connID, rest, err := extractConnFlag(args[1:])
	if err != nil {
		return err
	}
	if flagErr := RejectUnknownFlags(rest); flagErr != nil {
		if errors.Is(flagErr, flag.ErrHelp) {
			RenderLines(vpnRelayUsage)
			return nil
		}
		return flagErr
	}

	var targetProfile string
	var msg string

	switch sub {
	case "set":
		if len(rest) != 1 {
			return errors.New("usage: amnis vpn relay set <host:port> [--conn <id>]")
		}
		relay, parseErr := config.ParseRelayEndpoint(rest[0])
		if parseErr != nil {
			return parseErr
		}
		err = mgr.Update(func(c *config.AmnisConfig) error {
			idx, findErr := findConnectionIndex(c.Connections, connID)
			if findErr != nil {
				return findErr
			}
			c.Connections[idx].Relay = relay
			targetProfile = c.Connections[idx].Profile
			msg = fmt.Sprintf("Relay for connection %q set to %s (enabled)", c.Connections[idx].ID, relay.Endpoint())
			return nil
		})

	case "on", "off":
		enable := sub == "on"
		err = mgr.Update(func(c *config.AmnisConfig) error {
			idx, findErr := findConnectionIndex(c.Connections, connID)
			if findErr != nil {
				return findErr
			}
			if c.Connections[idx].Relay == nil || c.Connections[idx].Relay.Endpoint() == "" {
				return fmt.Errorf("vpn relay: connection %q has no relay configured; run 'amnis vpn relay set <host:port>' first", c.Connections[idx].ID)
			}
			c.Connections[idx].Relay.Enabled = enable
			targetProfile = c.Connections[idx].Profile
			stateLabel := "disabled"
			if enable {
				stateLabel = "enabled"
			}
			msg = fmt.Sprintf("Relay for connection %q (%s) %s", c.Connections[idx].ID, c.Connections[idx].Relay.Endpoint(), stateLabel)
			return nil
		})

	case "clear", "del", "rm":
		err = mgr.Update(func(c *config.AmnisConfig) error {
			idx, findErr := findConnectionIndex(c.Connections, connID)
			if findErr != nil {
				return findErr
			}
			c.Connections[idx].Relay = nil
			targetProfile = c.Connections[idx].Profile
			msg = fmt.Sprintf("Relay cleared for connection %q", c.Connections[idx].ID)
			return nil
		})

	default:
		return fmt.Errorf("unknown vpn relay command %q (%s)", sub, vpnRelayUsage)
	}

	if err != nil {
		return err
	}
	if IsSystemManagedProfile(targetProfile) {
		msg += fmt.Sprintf("\nNote: %q is a system-managed Keenetic interface; configure its Cascade endpoint directly in Keenetic Web UI.", targetProfile)
	}
	callReload(onReload)
	RenderLines(msg)
	return nil
}

func renderVPNRelayStatus(cfg *config.AmnisConfig) error {
	if cfg == nil || len(cfg.Connections) == 0 {
		RenderLines("No active VPN connections configured.")
		return nil
	}
	var b strings.Builder
	for _, conn := range cfg.Connections {
		status := "direct (no relay)"
		if conn.Relay != nil && conn.Relay.Endpoint() != "" {
			if conn.Relay.Enabled {
				status = "enabled -> " + conn.Relay.Endpoint()
			} else {
				status = "disabled (" + conn.Relay.Endpoint() + ")"
			}
		}
		fmt.Fprintf(&b, "%-16s profile=%-20s relay=%s\n", conn.ID, conn.Profile, status)
	}
	RenderLines(strings.TrimRight(b.String(), "\n"))
	return nil
}

func extractConnFlag(args []string) (connID string, rest []string, err error) {
	rest = make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if args[i] == "--conn" || args[i] == "-conn" {
			if i+1 >= len(args) {
				return "", nil, errors.New("flag --conn requires a connection ID")
			}
			i++
			connID = strings.TrimSpace(args[i])
			continue
		}
		if val, ok := strings.CutPrefix(args[i], "--conn="); ok {
			connID = strings.TrimSpace(val)
			continue
		}
		rest = append(rest, args[i])
	}
	return connID, rest, nil
}

func findConnectionIndex(conns []config.ActiveConnection, connID string) (int, error) {
	if len(conns) == 0 {
		return -1, errors.New("vpn relay: no active VPN connection configured; run 'amnis vpn set' first")
	}
	if connID == "" {
		return 0, nil
	}
	for i := range conns {
		if conns[i].ID == connID || conns[i].Profile == connID {
			return i, nil
		}
	}
	return -1, fmt.Errorf("vpn relay: connection %q not found", connID)
}

// ParseVPNSetArgs extracts a profile source and optional --relay <host:port> flag.
func ParseVPNSetArgs(args []string) (source string, relay *config.RelayConfig, err error) {
	var rawParts []string
	var relayArg string
	for i := 0; i < len(args); i++ {
		if IsHelpFlag(args[i]) {
			return "", nil, flag.ErrHelp
		}
		if args[i] == "--relay" || args[i] == "-relay" {
			if i+1 >= len(args) {
				return "", nil, errors.New("flag --relay requires <host:port>")
			}
			i++
			relayArg = strings.TrimSpace(args[i])
			continue
		}
		if val, ok := strings.CutPrefix(args[i], "--relay="); ok {
			relayArg = strings.TrimSpace(val)
			continue
		}
		if strings.HasPrefix(args[i], "-") && args[i] != "-" {
			return "", nil, fmt.Errorf("unknown flag: %s", args[i])
		}
		rawParts = append(rawParts, args[i])
	}
	source = strings.TrimSpace(strings.Join(rawParts, " "))
	if source == "" {
		return "", nil, errors.New("usage: amnis vpn set <vpn://... | path/to/profile.conf> [--relay <host:port>]")
	}
	if relayArg != "" {
		relay, err = config.ParseRelayEndpoint(relayArg)
		if err != nil {
			return "", nil, err
		}
	}
	return source, relay, nil
}

// DetectEmbeddedRelay inspects a stored AWG profile for embedded AmneziaVPN cascade relay fields.
func DetectEmbeddedRelay(store *vpn.Store, filename string) *config.RelayConfig {
	data, err := store.Get(filename)
	if err != nil {
		return nil
	}
	parsed, err := parsers.Parse(string(data), nil)
	if err != nil || parsed.RelayHost == "" || parsed.RelayPort == 0 {
		return nil
	}
	return &config.RelayConfig{Enabled: true, Host: parsed.RelayHost, Port: parsed.RelayPort}
}

// IsSystemManagedProfile reports whether profile references a router-owned WireGuard/nwg interface.
func IsSystemManagedProfile(profile string) bool {
	p := strings.TrimSpace(profile)
	return strings.HasPrefix(p, "Wireguard") || strings.HasPrefix(p, "nwg")
}
