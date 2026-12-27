// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package tui

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/diag"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/platform/keenetic"
	"github.com/AmnisProject/amnis/internal/sysctx"
)

// StatusOptions holds runtime flags for status rendering.
type StatusOptions struct {
	PIDFile  string
	IsPaused bool
}

// RenderStatus writes a styled ANSI health report to w.
func RenderStatus(w io.Writer, cfg *config.AmnisConfig, opts StatusOptions) {
	writeln(w, Banner("AMNIS SENTINEL STATUS", "Keenetic Policy Routing & AmneziaWG 3.1+ Core"))
	renderSystemSection(w, cfg, opts)
	renderTunnelSection(w, cfg)
	renderDataPlaneSection(w, cfg)
	renderDNSSection(w, cfg)
	writeln(w)
}

func renderSystemSection(w io.Writer, cfg *config.AmnisConfig, opts StatusOptions) {
	writeln(w, Section("", "SYSTEM & DAEMON"))
	pidStr, alive := readLivePID(opts.PIDFile)

	var stateStr string
	switch {
	case opts.IsPaused && alive:
		stateStr = BadgeWarn(fmt.Sprintf("PAUSED (PID %s)", pidStr))
	case opts.IsPaused:
		stateStr = BadgeWarn("PAUSED")
	case alive:
		stateStr = BadgeOK(fmt.Sprintf("RUNNING (PID %s)", pidStr))
	case pidStr != "":
		stateStr = BadgeErr(fmt.Sprintf("STOPPED (stale PID %s) · run 'amnis service start'", pidStr))
	default:
		stateStr = BadgeErr("STOPPED · run 'amnis service start'")
	}
	writeln(w, KV("Daemon State", stateStr))

	if sc := sysctx.Get(); sc != nil && sc.Model != "" {
		writeln(w, KV("Router Hardware", fmt.Sprintf("%s · %s · %s", Bold(sc.Model), Cyan(sc.Arch), Gray(sc.Hostname))))
	}

	var metrics []string
	if alive {
		if memStr := readProcVmRSS(pidStr); memStr != "" {
			metrics = append(metrics, "VmRSS: "+BoldCyan(memStr))
		}
	}
	if loadStr := readLoadAvg(); loadStr != "" {
		metrics = append(metrics, "Load: "+Bold(loadStr))
	}
	if upStr := readUptime(); upStr != "" {
		metrics = append(metrics, "Up: "+Gray(upStr))
	}
	if len(metrics) > 0 {
		writeln(w, KV("System Telemetry", strings.Join(metrics, Gray(" · "))))
	}
	if cfg != nil {
		if cfg.WebUI.Enabled {
			writeln(w, KV("WebUI Panel", BadgeOK(fmt.Sprintf("ENABLED (:%d)", cfg.WebUI.EffectivePort()))))
		} else {
			writeln(w, KV("WebUI Panel", Gray("DISABLED (0 RAM · run 'amnis webui enable')")))
		}
	}
}

func readLivePID(pidFile string) (pidStr string, alive bool) {
	if pidFile == "" {
		return "", false
	}
	b, err := os.ReadFile(pidFile)
	if err != nil {
		return "", false
	}
	pidStr = strings.TrimSpace(string(b))
	pid, err := strconv.Atoi(pidStr)
	if err != nil || pid <= 0 {
		return pidStr, false
	}
	return pidStr, syscall.Kill(pid, 0) == nil
}

func renderTunnelSection(w io.Writer, cfg *config.AmnisConfig) {
	writeln(w, Section("", "AMNEZIAWG 3.1+ TUNNEL"))
	var activeConns []*config.ActiveConnection
	if cfg != nil {
		for i := range cfg.Connections {
			if cfg.Connections[i].Enabled {
				activeConns = append(activeConns, &cfg.Connections[i])
			}
		}
	}
	if len(activeConns) == 0 {
		writeln(w, KV("Active Profile", BadgeWarn("None configured · run 'amnis setup'")))
		return
	}

	for idx, active := range activeConns {
		pol := config.ResolveRoutePolicy(active.RouteID)
		ifaceName := diag.DetectTunnelIfaceForConnection(active)
		displayIface := ifaceName
		if displayIface == "" {
			displayIface = "none"
		}
		label := "Active Profile"
		if idx > 0 {
			label = fmt.Sprintf("Profile #%d", idx+1)
		}
		writeln(w, KV(label, fmt.Sprintf("%s %s", Bold(active.Profile), Gray(fmt.Sprintf("(iface: %s, table %d)", displayIface, pol.TableID)))))
		if active.Relay != nil && active.Relay.Endpoint() != "" {
			if active.Relay.Enabled {
				writeln(w, KV("Cascade Relay", BadgeOK(active.Relay.Endpoint())))
			} else {
				writeln(w, KV("Cascade Relay", Gray(active.Relay.Endpoint()+" (disabled)")))
			}
		}
		if ifaceName == "" {
			writeln(w, KV("Tunnel Interface", BadgeWarn("DOWN / Pending (not provisioned)")))
			continue
		}
		if iface, err := net.InterfaceByName(ifaceName); err == nil && (iface.Flags&net.FlagUp) != 0 {
			writeln(w, KV("Tunnel Interface", BadgeOK(fmt.Sprintf("UP (%s · %s)", ifaceName, readInterfaceIPv4(iface)))))
		} else {
			writeln(w, KV("Tunnel Interface", BadgeWarn(fmt.Sprintf("DOWN / Pending (%s)", ifaceName))))
		}

		rxBytes, txBytes := readSysNetStat(ifaceName, "rx_bytes"), readSysNetStat(ifaceName, "tx_bytes")
		endpoint, hsAge, uapiRX, uapiTX := readAWGUserspaceUAPI(ifaceName)
		if uapiRX > 0 || uapiTX > 0 {
			rxBytes, txBytes = uapiRX, uapiTX
		}
		if endpoint != "" {
			hsLabel := "awaiting handshake"
			if hsAge != "" {
				hsLabel = "handshake " + hsAge + " ago"
			}
			writeln(w, KV("Remote Endpoint", fmt.Sprintf("%s · %s", BoldCyan(endpoint), Gray(hsLabel))))
		}
		writeln(w, KV("Tunnel Traffic", fmt.Sprintf("%s %s   %s %s",
			Green("↓ RX:"), Bold(formatBytes(rxBytes)),
			Amber("↑ TX:"), Bold(formatBytes(txBytes)))))
	}
}

func renderDataPlaneSection(w io.Writer, cfg *config.AmnisConfig) {
	writeln(w, Section("", "POLICY ROUTING & DATA PLANE"))
	br := keenetic.NormalizeBridgeName(cfg.Network.AnchorInterface)
	segDesc := Bold(br) + " (Main Home LAN)"
	if br != "br0" && br != "" {
		segDesc = fmt.Sprintf("%s %s", BoldCyan(br), Green("(Split Wi-Fi · RFC1918 Bypass ON)"))
	}
	writeln(w, KV("Protected Segment", segDesc))

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for _, pol := range config.ActiveRoutePolicies(cfg) {
		route := "(empty)"
		if out, err := exec.CommandContext(ctx, "ip", "route", "show", "table", strconv.Itoa(pol.TableID)).Output(); err == nil {
			if r := strings.TrimSpace(string(out)); r != "" {
				route = Truncate(strings.ReplaceAll(r, "\n", " | "), 48)
			}
		}
		tableKey := fmt.Sprintf("PBR Table %d", pol.TableID)
		if route != "(empty)" {
			writeln(w, KV(tableKey, BadgeOK(route)))
		} else {
			writeln(w, KV(tableKey, BadgeWarn("(empty)")))
		}
		entries := "0"
		if out, err := exec.CommandContext(ctx, "ipset", "list", pol.IPSetName).Output(); err == nil {
			entries = countIPSetEntries(string(out))
		}
		writeln(w, KV("IPSet "+pol.IPSetName, BoldGreen(entries)+" entries"))
	}

	if n := len(cfg.Devices); n > 0 {
		writeln(w, KV("Device Policies", BoldAmber(strconv.Itoa(n))+" custom MAC rule(s)"))
	}
	names := make([]string, 0, len(cfg.ULM.Providers))
	for _, p := range cfg.ULM.Providers {
		names = append(names, p.Name)
	}
	ulmSummary := fmt.Sprintf("%d active", len(names))
	if len(names) > 0 {
		ulmSummary = fmt.Sprintf("%d active (%s)", len(names), Truncate(strings.Join(names, ", "), 42))
	}
	writeln(w, KV("ULM Routing Lists", ulmSummary))
}

func renderDNSSection(w io.Writer, cfg *config.AmnisConfig) {
	writeln(w, Section("", "DNS MICRO-PROXY & HARDENING"))
	writeln(w, KV("DNS Listener", fmt.Sprintf("%s (127.0.0.1:%d UDP+TCP)", Bold(cfg.DNS.Mode), cfg.DNS.ListenPort)))
	writeln(w, KV("Hardening Guards", fmt.Sprintf("DisableIPv6=%s · ForceDoH=%s",
		enabledBadge(cfg.Network.DisableIPv6), enabledBadge(cfg.DNS.ForceDoH))))
	if !cfg.DNS.ForceDoH {
		writeln(w, KV("DoH Warning", BadgeWarn("ForceDoH is OFF — ISP may inspect/spoof plain DNS (enable via 'amnis dns doh on')")))
	}
	if cfg.DNS.LocalUpstream != "" {
		writeln(w, KV("Local DNS (AGH)", BoldCyan(cfg.DNS.LocalUpstream)))
	}
	if recent := readTailLines(platform.DefaultPaths().QueryLogFile, 4); len(recent) > 0 {
		writeln(w, "  "+Gray("Recent DNS Activity:"))
		for _, ln := range recent {
			writeln(w, "    "+formatCompactDNSLine(ln))
		}
	}
}
