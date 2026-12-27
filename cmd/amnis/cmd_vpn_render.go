// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"fmt"
	"net"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/vpn"
	"github.com/AmnisProject/amnis/internal/platform/keenetic/keeneticvpn"
	"github.com/AmnisProject/amnis/internal/platform/rci"
	"github.com/AmnisProject/amnis/internal/platform/tui"
)

type vpnTableData struct {
	ctx    context.Context
	cfg    *config.AmnisConfig
	store  *vpn.Store
	client rci.KeeneticClient
}

func renderVPN(v any) error {
	switch t := v.(type) {
	case vpnTableData:
		return renderVPNTable(t.ctx, t.cfg, t.store, t.client)
	case string:
		fmt.Println(t)
		return nil
	default:
		return nil
	}
}

func renderVPNTable(ctx context.Context, cfg *config.AmnisConfig, store *vpn.Store, client rci.KeeneticClient) error {
	localProfiles, _ := store.List()
	var liveIfaces []rci.InterfaceStatus
	if client != nil {
		liveIfaces, _ = client.GetInterfaces(ctx)
	}

	registry := make(map[string]config.ActiveConnection)
	for _, conn := range cfg.Connections {
		registry[conn.Profile] = conn
	}
	liveMap := make(map[string]rci.InterfaceStatus)
	for i := range liveIfaces {
		if liveIfaces[i].Type == keeneticvpn.TypeWireguard {
			liveMap[liveIfaces[i].ID] = liveIfaces[i]
		}
	}

	fmt.Printf("\n  %s %s %s %s %s\n",
		tui.Gray(tui.PadRight("PROFILE", 18)),
		tui.Gray(tui.PadRight("ENDPOINT", 24)),
		tui.Gray(tui.PadRight("IFACE", 10)),
		tui.Gray(tui.PadRight("STATE", 12)),
		tui.Gray("IP"))
	fmt.Println("  " + tui.Gray(strings.Repeat("─", 74)))

	for _, p := range localProfiles {
		state, ifaceName, internalIP := "UNAPPLIED", "-", "-"
		endpoint := p.Endpoint
		if conn, ok := registry[p.Name]; ok {
			endpoint = vpn.FormatConnectionPath(p.Endpoint, conn.Relay)
			ifaceName = resolveRenderIfaceName(&conn, liveIfaces)
			if !conn.Enabled {
				state = "OFF"
			} else if live, up := findLiveInterface(liveMap, liveIfaces, ifaceName, conn.ID); up {
				ifaceName = live.ID
				if live.Connected.Value() {
					state = "ACTIVE (UP)"
					if live.IP != nil && len(live.IP.Address) > 0 {
						internalIP = live.IP.Address[0].Address
					} else if live.Address != "" {
						internalIP = live.Address
					}
				} else {
					state = "ACTIVE (DN)"
				}
			} else if kIface, kErr := net.InterfaceByName(ifaceName); kErr == nil && (kIface.Flags&net.FlagUp) != 0 {
				state = "ACTIVE (UP)"
				if addrs, aErr := kIface.Addrs(); aErr == nil && len(addrs) > 0 {
					internalIP = strings.Split(addrs[0].String(), "/")[0]
				}
			} else {
				state = "PENDING"
			}
		}
		stateStyled := tui.Gray(tui.PadRight(state, 12))
		if state == "ACTIVE (UP)" {
			stateStyled = tui.Green(tui.PadRight(state, 12))
		} else if strings.HasPrefix(state, "ACTIVE") || state == "PENDING" {
			stateStyled = tui.Amber(tui.PadRight(state, 12))
		}
		fmt.Printf("  %s %s %s %s %s\n",
			tui.Bold(tui.PadRight(p.Name, 18)),
			tui.PadRight(endpoint, 24),
			tui.Cyan(tui.PadRight(ifaceName, 10)),
			stateStyled, tui.Truncate(internalIP, 15))
	}

	for i := range liveIfaces {
		if liveIfaces[i].Type != keeneticvpn.TypeWireguard || keeneticvpn.IsAmnisOwned(&liveIfaces[i]) {
			continue
		}
		ip := "-"
		if liveIfaces[i].IP != nil && len(liveIfaces[i].IP.Address) > 0 {
			ip = liveIfaces[i].IP.Address[0].Address
		} else if liveIfaces[i].Address != "" {
			ip = liveIfaces[i].Address
		}
		stateStyled := tui.Amber(tui.PadRight("SYSTEM", 12))
		if conn, ok := registry[liveIfaces[i].ID]; ok && conn.Enabled {
			if liveIfaces[i].Connected.Value() {
				stateStyled = tui.Green(tui.PadRight("ACTIVE (UP)", 12))
			} else {
				stateStyled = tui.Amber(tui.PadRight("ACTIVE (DN)", 12))
			}
		}
		fmt.Printf("  %s %s %s %s %s\n",
			tui.Gray(tui.PadRight("(system)", 18)),
			tui.Gray(tui.PadRight("external", 24)),
			tui.Cyan(tui.PadRight(liveIfaces[i].ID, 10)),
			stateStyled, tui.Truncate(ip, 15))
	}
	fmt.Println()
	return nil
}

func resolveRenderIfaceName(conn *config.ActiveConnection, liveIfaces []rci.InterfaceStatus) string {
	if strings.TrimSpace(conn.Interface) != "" {
		return conn.Interface
	}
	if strings.EqualFold(conn.Backend, "native") {
		wantDesc := keeneticvpn.AmnisVPNDescription + ":" + conn.ID
		for i := range liveIfaces {
			if keeneticvpn.IsAmnisOwned(&liveIfaces[i]) &&
				(liveIfaces[i].Description == wantDesc || liveIfaces[i].Description == keeneticvpn.AmnisVPNDescription) {
				return liveIfaces[i].ID
			}
		}
		return "native"
	}
	return "awg0"
}

func findLiveInterface(liveMap map[string]rci.InterfaceStatus, liveIfaces []rci.InterfaceStatus, ifaceName, connID string) (rci.InterfaceStatus, bool) {
	if live, ok := liveMap[ifaceName]; ok {
		return live, true
	}
	wantDesc := keeneticvpn.AmnisVPNDescription + ":" + connID
	for i := range liveIfaces {
		if keeneticvpn.IsAmnisOwned(&liveIfaces[i]) &&
			(liveIfaces[i].Description == wantDesc || liveIfaces[i].Description == keeneticvpn.AmnisVPNDescription) {
			return liveIfaces[i], true
		}
	}
	return rci.InterfaceStatus{}, false
}
