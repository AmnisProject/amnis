// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package diag provides shared diagnostics (5-stage doctor, domain trace probe,
// and sanitized diagnostic bundle collection) used by both CLI and Control API.
package diag

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/platform"
)

// CheckStatus enumerates health states for structured diagnostics.
type CheckStatus string

// Canonical diagnostic check statuses.
const (
	StatusOK    CheckStatus = "ok"
	StatusWarn  CheckStatus = "warn"
	StatusError CheckStatus = "error"
)

// CheckResult represents a single diagnostic check outcome.
type CheckResult struct {
	ID      string      `json:"id"`
	Name    string      `json:"name"`
	Status  CheckStatus `json:"status"`
	Summary string      `json:"summary"`
}

// DoctorReport aggregates the 5-stage live end-to-end self-test.
type DoctorReport struct {
	Healthy  bool          `json:"healthy"`
	Failures int           `json:"failures"`
	Checks   []CheckResult `json:"checks"`
}

// RunDoctor executes the 5-stage live router health check.
func RunDoctor(ctx context.Context, cfg *config.AmnisConfig, pidFile string) DoctorReport {
	return RunDoctorStream(ctx, cfg, pidFile, nil)
}

// RunDoctorStream executes the 5-stage live router health check, invoking onCheck
// after each stage completes so interactive CLIs can stream progress immediately.
func RunDoctorStream(
	ctx context.Context,
	cfg *config.AmnisConfig,
	pidFile string,
	onCheck func(idx, total int, res CheckResult),
) DoctorReport {
	const totalStages = 5
	checks := make([]CheckResult, 0, totalStages)
	failures := 0
	emit := func(res CheckResult) {
		if res.Status == StatusError {
			failures++
		}
		checks = append(checks, res)
		if onCheck != nil {
			onCheck(len(checks), totalStages, res)
		}
	}

	// Stage 1: Daemon & PID liveness.
	if pid, alive := IsProcessAlive(pidFile); alive {
		emit(CheckResult{
			ID:      "daemon",
			Name:    "Daemon Process",
			Status:  StatusOK,
			Summary: fmt.Sprintf("RUNNING (PID %d)", pid),
		})
	} else {
		emit(CheckResult{
			ID:      "daemon",
			Name:    "Daemon Process",
			Status:  StatusError,
			Summary: fmt.Sprintf("NOT RUNNING (%s absent or stale)", pidFile),
		})
	}

	// Stage 2: Tunnel interface link state.
	tunIface := DetectTunnelIface(cfg)
	if iface, err := net.InterfaceByName(tunIface); err == nil && (iface.Flags&net.FlagUp) != 0 {
		emit(CheckResult{
			ID:      "tunnel",
			Name:    "AmneziaWG 3.1+ Link",
			Status:  StatusOK,
			Summary: fmt.Sprintf("UP (%s, MTU %d)", tunIface, iface.MTU),
		})
	} else {
		emit(CheckResult{
			ID:      "tunnel",
			Name:    "AmneziaWG 3.1+ Link",
			Status:  StatusError,
			Summary: fmt.Sprintf("DOWN (%s not active)", tunIface),
		})
	}

	// Stage 3: PBR Table 100 & Netfilter Data Plane (iptables AMNIS_MANGLE or nftables inet amnis).
	routeOut, routeErr := exec.CommandContext(ctx, "ip", "route", "show", "table", strconv.Itoa(config.DefaultTableID)).Output()
	fwLabel, fwErr := checkFirewallTable(ctx)
	if routeErr == nil && strings.Contains(string(routeOut), "default") && fwErr == nil {
		firstLine := strings.TrimSpace(strings.Split(string(routeOut), "\n")[0])
		emit(CheckResult{
			ID:      "pbr",
			Name:    "PBR & Netfilter",
			Status:  StatusOK,
			Summary: fmt.Sprintf("%s + Table %d (%s)", fwLabel, config.DefaultTableID, firstLine),
		})
	} else {
		emit(CheckResult{
			ID:      "pbr",
			Name:    "PBR & Netfilter",
			Status:  StatusError,
			Summary: fmt.Sprintf("Missing %s or Table %d route", fwLabel, config.DefaultTableID),
		})
	}

	// Stage 4: DNS Micro-Proxy A + AAAA Guard.
	port := ListenPort(cfg)
	dnsAddr := fmt.Sprintf("127.0.0.1:%d", port)
	aIPs, aaaaCount, dnsErr := ProbeLocalDNS(dnsAddr, "chatgpt.com.")
	disableIPv6 := cfg != nil && cfg.Network.DisableIPv6
	if dnsErr == nil && len(aIPs) > 0 && (!disableIPv6 || aaaaCount == 0) {
		emit(CheckResult{
			ID:      "dns",
			Name:    fmt.Sprintf("DNS Proxy (:%d)", port),
			Status:  StatusOK,
			Summary: fmt.Sprintf("chatgpt.com -> %d IPv4 A record(s), AAAA=%d", len(aIPs), aaaaCount),
		})
	} else {
		emit(CheckResult{
			ID:      "dns",
			Name:    fmt.Sprintf("DNS Proxy (:%d)", port),
			Status:  StatusError,
			Summary: fmt.Sprintf("probe failed (err=%v, A=%d, AAAA=%d)", dnsErr, len(aIPs), aaaaCount),
		})
	}

	// Stage 5: E2E Egress Trace over Tunnel Interface.
	traceInfo, traceErr := ProbeTunnelTrace(ctx, tunIface)
	if traceErr == nil {
		emit(CheckResult{
			ID:      "egress",
			Name:    "Tunnel Egress Trace",
			Status:  StatusOK,
			Summary: traceInfo,
		})
	} else {
		emit(CheckResult{
			ID:      "egress",
			Name:    "Tunnel Egress Trace",
			Status:  StatusWarn,
			Summary: "Skipped / unreachable (" + traceErr.Error() + ")",
		})
	}

	return DoctorReport{
		Healthy:  failures == 0,
		Failures: failures,
		Checks:   checks,
	}
}

// ListenPort resolves the active DNS micro-proxy port from cfg or default.
func ListenPort(cfg *config.AmnisConfig) int {
	if cfg != nil && cfg.DNS.ListenPort > 0 {
		return cfg.DNS.ListenPort
	}
	return config.DefaultListenPort
}

// IsProcessAlive reads pidFile and checks liveness via kill(pid, 0).
func IsProcessAlive(pidFile string) (int, bool) {
	data, err := os.ReadFile(pidFile)
	if err != nil {
		return 0, false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 1 {
		return 0, false
	}
	err = syscall.Kill(pid, 0)
	return pid, err == nil || errors.Is(err, syscall.EPERM)
}

// DetectTunnelIface returns the primary active tunnel interface name.
func DetectTunnelIface(cfg *config.AmnisConfig) string {
	if cfg != nil {
		for _, c := range cfg.Connections {
			if !c.Enabled {
				continue
			}
			if c.Interface != "" {
				return c.Interface
			}
			if strings.HasPrefix(c.Profile, "nwg") || strings.HasPrefix(c.Profile, "awg") {
				return c.Profile
			}
			if strings.HasPrefix(c.Profile, "Wireguard") {
				return "nwg" + strings.TrimPrefix(c.Profile, "Wireguard")
			}
		}
	}
	if _, err := net.InterfaceByName("awg0"); err == nil {
		return "awg0"
	}
	ifaces, _ := net.Interfaces()
	for _, iface := range ifaces {
		if strings.HasPrefix(iface.Name, "awg") || strings.HasPrefix(iface.Name, "nwg") {
			return iface.Name
		}
	}
	return "awg0"
}

func checkFirewallTable(ctx context.Context) (string, error) {
	if platform.DefaultPaths().Platform == "openwrt" {
		return "nft inet amnis", exec.CommandContext(ctx, "nft", "list", "table", "inet", "amnis").Run()
	}
	return "AMNIS_MANGLE", exec.CommandContext(ctx, "iptables", "-w", "-t", "mangle", "-L", "AMNIS_MANGLE", "-n").Run()
}
