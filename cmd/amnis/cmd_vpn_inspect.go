// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/vpn"
	"github.com/AmnisProject/amnis/internal/platform/rci"
	"github.com/AmnisProject/amnis/internal/platform/tui"
	"github.com/AmnisProject/amnis/pkg/parsers"
)

func runVPNInspect(ctx context.Context, args []string, cfg *config.AmnisConfig, store *vpn.Store, client rci.KeeneticClient) error {
	asJSON := hasFlag(args, "--json")
	var target string
	for _, a := range args {
		if !strings.HasPrefix(a, "-") && target == "" {
			target = strings.TrimSpace(a)
		}
	}
	var conn *config.ActiveConnection
	if cfg != nil {
		for i := range cfg.Connections {
			c := cfg.Connections[i]
			if (target != "" && (c.Profile == target || c.ID == target)) || (target == "" && c.Enabled) {
				conn = &c
				if target == "" {
					target = c.Profile
				}
				break
			}
		}
	}
	if target == "" {
		return errors.New("vpn inspect: no active profile configured; pass a profile name")
	}

	routeID := uint32(1)
	backend := "auto"
	if conn != nil {
		if conn.RouteID > 0 {
			routeID = conn.RouteID
		}
		if conn.Backend != "" {
			backend = conn.Backend
		}
	}
	pol := config.ResolveRoutePolicy(routeID)

	raw, err := store.Get(target)
	if err != nil {
		return inspectSystemVPNCLI(ctx, target, pol, asJSON, client)
	}
	tCfg, err := parsers.Parse(string(raw), nil)
	if err != nil {
		return fmt.Errorf("vpn inspect: parse %s: %w", target, err)
	}

	obfs, hpOn, dcOn, cpsCount := extractObfsSummary(tCfg)
	summary := map[string]any{
		"profile":           target,
		"source":            "store",
		"backend":           backend,
		"endpoint":          tCfg.Endpoint,
		"address":           strings.Join(tCfg.Address, ", "),
		"mtu":               tCfg.MTU,
		"keepalive":         tCfg.PersistentKeepalive,
		"public_key":        shortFP(tCfg.Auth["PublicKey"]),
		"table_id":          pol.TableID,
		"fwmark":            fmt.Sprintf("0x%x", pol.Fwmark),
		"header_protection": hpOn,
		"disable_cookies":   dcOn,
		"cps_count":         cpsCount,
		"obfs_params":       obfs,
	}
	if conn != nil && conn.Relay != nil && conn.Relay.Enabled {
		summary["relay"] = conn.Relay.Endpoint()
	}
	if asJSON {
		return writeJSON(os.Stdout, summary)
	}
	renderStoreVPNInspect(target, backend, conn, tCfg, pol, obfs, hpOn, dcOn, cpsCount)
	return nil
}

func extractObfsSummary(tCfg *parsers.TransportConfig) (obfs map[string]string, hpOn, dcOn bool, cpsCount int) {
	obfs = make(map[string]string)
	for _, k := range []string{"Jc", "Jmin", "Jmax", "S1", "S2", "S3", "S4", "H1", "H2", "H3", "H4"} {
		if v, ok := tCfg.Obfs[k]; ok {
			if s := formatCLIObfs(v); s != "" {
				obfs[k] = s
			}
		}
	}
	hpOn = formatCLIObfs(tCfg.Obfs["HeaderProtectionKey"]) != ""
	dcRaw := strings.ToLower(formatCLIObfs(tCfg.Obfs["DisableCookies"]))
	dcOn = dcRaw == "true" || dcRaw == "1" || dcRaw == "on"
	for _, k := range []string{"I1", "I2", "I3", "I4", "I5"} {
		if formatCLIObfs(tCfg.Obfs[k]) != "" {
			cpsCount++
		}
	}
	return obfs, hpOn, dcOn, cpsCount
}

func renderStoreVPNInspect(
	target, backend string,
	conn *config.ActiveConnection,
	tCfg *parsers.TransportConfig,
	pol config.RoutePolicy,
	obfs map[string]string,
	hpOn, dcOn bool,
	cpsCount int,
) {
	renderLines(
		tui.Banner("AMNIS VPN INSPECTOR", target),
		tui.KV("Mode / Backend", tui.BoldCyan("store ("+backend+")")),
		tui.KV("Endpoint", tui.Bold(tCfg.Endpoint)),
	)
	if conn != nil && conn.Relay != nil && conn.Relay.Enabled {
		renderLines(tui.KV("Cascade Relay", tui.BoldCyan(conn.Relay.Endpoint())))
	}
	renderLines(
		tui.KV("Address / MTU", fmt.Sprintf("%s · MTU %d", strings.Join(tCfg.Address, ", "), tCfg.MTU)),
		tui.KV("Public Key", tui.Gray(shortFP(tCfg.Auth["PublicKey"]))),
		tui.KV("Routing Policy", fmt.Sprintf("Table %d · fwmark 0x%x (route #%d)", pol.TableID, pol.Fwmark, pol.RouteID)),
		tui.KV("AWG 3.1+ Mode A", fmt.Sprintf("HeaderProtection=%v · DisableCookies=%v · CPS=%d", hpOn, dcOn, cpsCount)),
	)
	if len(obfs) > 0 {
		keys := make([]string, 0, len(obfs))
		for k := range obfs {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, k+"="+obfs[k])
		}
		renderLines(tui.KV("Obfuscation", tui.Gray(strings.Join(parts, " · "))))
	}
	renderLines("")
}

func inspectSystemVPNCLI(ctx context.Context, target string, pol config.RoutePolicy, asJSON bool, client rci.KeeneticClient) error {
	var found *rci.InterfaceStatus
	if client != nil {
		if ifaces, err := client.GetInterfaceSnapshot(ctx); err == nil {
			for i := range ifaces {
				if strings.EqualFold(ifaces[i].ID, target) {
					cp := ifaces[i]
					found = &cp
					break
				}
			}
		}
	}
	if found == nil {
		return fmt.Errorf("vpn inspect: profile %q not found in store or Keenetic RCI", target)
	}
	ep := "SYSTEM"
	hsSec := 0
	if found.Wireguard != nil && len(found.Wireguard.Peer) > 0 {
		p := found.Wireguard.Peer[0]
		if p.RemoteAddress != "" {
			ep = fmt.Sprintf("%s:%d", p.RemoteAddress, p.RemotePort)
		}
		hsSec = p.LastHandshake
	}
	summary := map[string]any{
		"profile":       found.ID,
		"source":        "system",
		"iface":         fmt.Sprintf("nwg%d", found.Index),
		"endpoint":      ep,
		"address":       found.Address,
		"mtu":           found.MTU,
		"connected":     found.Link.Value() && found.Connected.Value(),
		"handshake_sec": hsSec,
		"table_id":      pol.TableID,
		"fwmark":        fmt.Sprintf("0x%x", pol.Fwmark),
	}
	if asJSON {
		return writeJSON(os.Stdout, summary)
	}
	renderLines(
		tui.Banner("AMNIS VPN INSPECTOR", found.ID+" (Keenetic System Tunnel)"),
		tui.KV("Interface", tui.BoldCyan(fmt.Sprintf("nwg%d (MTU %d)", found.Index, found.MTU))),
		tui.KV("Endpoint", tui.Bold(ep)),
		tui.KV("Address", found.Address),
		tui.KV("Routing Policy", fmt.Sprintf("Table %d · fwmark 0x%x (route #%d)", pol.TableID, pol.Fwmark, pol.RouteID)),
		"",
	)
	return nil
}

func normalizeBackendFlag(raw string) (string, error) {
	b := strings.ToLower(strings.TrimSpace(raw))
	switch b {
	case "", "auto":
		return "", nil
	case "native", "userspace":
		return b, nil
	default:
		return "", fmt.Errorf("invalid --backend %q (expected auto|native|userspace)", raw)
	}
}

func formatCLIObfs(v any) string {
	switch val := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(val)
	case []string:
		return strings.Join(val, "-")
	case int:
		return strconv.Itoa(val)
	case bool:
		return strconv.FormatBool(val)
	default:
		return strings.TrimSpace(fmt.Sprintf("%v", v))
	}
}

func shortFP(k string) string {
	k = strings.TrimSpace(k)
	if len(k) <= 14 {
		return k
	}
	return k[:8] + "…" + k[len(k)-6:]
}
