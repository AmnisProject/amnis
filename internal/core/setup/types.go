// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package setup provides the shared domain validation and activation engine
// used by the interactive CLI wizard, JSON presets, and the WebUI Setup Wizard.
package setup

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

// HookSpec describes the NDM netfilter hook parameters produced by setup activation.
type HookSpec struct {
	Bridge   string
	Port     int
	Mode     string
	VPNIface string
}

// Plan aggregates operator selections from CLI, JSON preset, or WebUI setup flows.
type Plan struct {
	Bridge           string
	VPNProfile       string
	Relay            *config.RelayConfig
	ULMProviderIDs   []string
	DisableIPv6      bool
	ForceDoH         bool
	LocalDNSUpstream string
	WebUI            *config.WebUIConfig

	// DeployRuntime triggers NDM hook, S96amnis init script, built-in ULM lists, and env file writes.
	DeployRuntime bool
	// StartService invokes Deps.StartService after deploying runtime artifacts.
	StartService bool
}

// Result summarizes the applied setup configuration.
type Result struct {
	Bridge       string
	VPNProfile   string
	VPNIface     string
	ListenPort   int
	ActiveLists  int
	WebUIEnabled bool
}

// Deps supplies platform side-effect callbacks so setup stays pure-domain and hermetic.
type Deps struct {
	ConfigMgr    *config.Manager
	Log          *logger.Logger
	EnvPath      string
	InstallHook  func(ctx context.Context, spec HookSpec) error
	DeployInit   func(ctx context.Context) error
	SyncBuiltin  func(ctx context.Context, listID string) error
	WriteEnv     func(path string, content []byte) error
	StartService func(ctx context.Context) error
}

// NormalizeBridgeName converts RCI bridge names ("Bridge0") to Linux kernel names ("br0"),
// falling back to the active platform's default LAN bridge ("br0" on Keenetic, "br-lan" on OpenWrt).
func NormalizeBridgeName(bridge string) string {
	b := strings.ToLower(strings.TrimSpace(bridge))
	if b == "" {
		if def := platform.DefaultPaths().DefaultBridge; def != "" {
			return def
		}
		return "br0"
	}
	if strings.HasPrefix(b, "bridge") {
		return "br" + strings.TrimPrefix(b, "bridge")
	}
	return b
}

// InferSystemTunnelIface maps router-managed VPN profile names to their kernel interface.
// Userspace config filenames (e.g. "awg31.conf", "awg-home.conf") return "" so the
// userspace provisioner assigns the canonical runtime interface (awg0).
func InferSystemTunnelIface(profile string) string {
	p := strings.TrimSpace(profile)
	if rest, ok := strings.CutPrefix(p, "nwg"); ok && isAllDigits(rest) {
		return p
	}
	if rest, ok := strings.CutPrefix(p, "awg"); ok && isAllDigits(rest) {
		return p
	}
	if rest, ok := strings.CutPrefix(p, "Wireguard"); ok && isAllDigits(rest) {
		return "nwg" + rest
	}
	return ""
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// IsValidHostOrHostPort checks whether val is a valid IP address or IP:port pair.
func IsValidHostOrHostPort(val string) bool {
	if net.ParseIP(val) != nil {
		return true
	}
	host, portStr, err := net.SplitHostPort(val)
	if err != nil || net.ParseIP(host) == nil {
		return false
	}
	port, err := strconv.Atoi(portStr)
	return err == nil && port >= 1 && port <= 65535
}

// ValidatePlan validates all user-supplied setup inputs before mutating state.
func ValidatePlan(plan *Plan) error {
	if plan == nil {
		return errors.New("setup: nil plan")
	}
	if plan.DeployRuntime && strings.TrimSpace(plan.Bridge) == "" {
		return errors.New("setup: bridge interface is required")
	}
	if trimmed := strings.TrimSpace(plan.LocalDNSUpstream); trimmed != "" && !IsValidHostOrHostPort(trimmed) {
		return fmt.Errorf("setup: invalid local DNS upstream %q (expected IP or IP:port)", trimmed)
	}
	if err := plan.Relay.Validate(); err != nil {
		return fmt.Errorf("setup: %w", err)
	}
	if plan.WebUI != nil {
		if err := plan.WebUI.Validate(); err != nil {
			return fmt.Errorf("setup: %w", err)
		}
	}
	return nil
}
