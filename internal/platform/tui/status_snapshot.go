// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package tui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/platform/keenetic"
	"github.com/AmnisProject/amnis/internal/sysctx"
)

// StatusSnapshot is the machine-readable representation for `amnis status --json`.
type StatusSnapshot struct {
	DaemonRunning bool     `json:"daemon_running"`
	DaemonPaused  bool     `json:"daemon_paused"`
	PID           string   `json:"pid,omitempty"`
	Model         string   `json:"model,omitempty"`
	Arch          string   `json:"arch,omitempty"`
	VmRSS         string   `json:"vm_rss,omitempty"`
	LoadAvg       string   `json:"load_avg,omitempty"`
	Uptime        string   `json:"uptime,omitempty"`
	Segment       string   `json:"segment"`
	WebUIEnabled  bool     `json:"webui_enabled"`
	WebUIPort     int      `json:"webui_port,omitempty"`
	ActiveTunnels []string `json:"active_tunnels"`
	ULMListCount  int      `json:"ulm_list_count"`
	DeviceRules   int      `json:"device_rules"`
	DNSMode       string   `json:"dns_mode"`
	DNSPort       int      `json:"dns_port"`
	DisableIPv6   bool     `json:"disable_ipv6"`
	ForceDoH      bool     `json:"force_doh"`
}

// BuildStatusSnapshot collects structured status data for JSON output.
func BuildStatusSnapshot(cfg *config.AmnisConfig, opts StatusOptions) StatusSnapshot {
	pidStr, alive := readLivePID(opts.PIDFile)
	snap := StatusSnapshot{
		DaemonRunning: alive,
		DaemonPaused:  opts.IsPaused,
		PID:           pidStr,
		LoadAvg:       readLoadAvg(),
		Uptime:        readUptime(),
		ActiveTunnels: []string{},
	}
	if alive {
		snap.VmRSS = readProcVmRSS(pidStr)
	}
	if sc := sysctx.Get(); sc != nil {
		snap.Model, snap.Arch = sc.Model, sc.Arch
	}
	if cfg != nil {
		snap.Segment = keenetic.NormalizeBridgeName(cfg.Network.AnchorInterface)
		snap.WebUIEnabled = cfg.WebUI.Enabled
		if cfg.WebUI.Enabled {
			snap.WebUIPort = cfg.WebUI.EffectivePort()
		}
		for _, c := range cfg.Connections {
			if c.Enabled {
				snap.ActiveTunnels = append(snap.ActiveTunnels, c.Profile)
			}
		}
		snap.ULMListCount = len(cfg.ULM.Providers)
		snap.DeviceRules = len(cfg.Devices)
		snap.DNSMode = cfg.DNS.Mode
		snap.DNSPort = cfg.DNS.ListenPort
		snap.DisableIPv6 = cfg.Network.DisableIPv6
		snap.ForceDoH = cfg.DNS.ForceDoH
	}
	return snap
}

func formatCompactDNSLine(raw string) string {
	domain := extractLogfmtField(raw, "domain")
	action := extractLogfmtField(raw, "action")
	if domain == "" {
		return Gray("• " + Truncate(raw, 70))
	}
	if action == "" {
		action = extractLogfmtField(raw, "msg")
	}
	tag := Gray(action)
	upper := strings.ToUpper(action)
	switch {
	case strings.Contains(upper, "UNLOCK"), strings.Contains(upper, "HIT"), strings.Contains(upper, "FULL"):
		tag = Green(upper)
	case strings.Contains(upper, "BYPASS"), strings.Contains(upper, "DIRECT"):
		tag = Amber(upper)
	}
	return fmt.Sprintf("• %s  %s", PadRight(domain, 40), tag)
}

func extractLogfmtField(line, key string) string {
	prefix := key + "="
	idx := strings.Index(line, prefix)
	if idx < 0 {
		return ""
	}
	val := line[idx+len(prefix):]
	if strings.HasPrefix(val, "\"") {
		if end := strings.IndexByte(val[1:], '"'); end >= 0 {
			return val[1 : end+1]
		}
	}
	if sp := strings.IndexByte(val, ' '); sp >= 0 {
		return val[:sp]
	}
	return val
}

func countIPSetEntries(out string) string {
	inMembers := false
	members := 0
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "Number of entries:") {
			return strings.TrimSpace(strings.TrimPrefix(line, "Number of entries:"))
		}
		if line == "Members:" {
			inMembers = true
			continue
		}
		if inMembers && line != "" {
			members++
		}
	}
	return strconv.Itoa(members)
}
