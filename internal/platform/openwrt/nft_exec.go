// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package openwrt provides native OpenWrt 23.05/24.10+ (fw4/nftables, procd, ubus/leases)
// platform adapters for cmd/amnis-wrt while keeping zero compile-time coupling to Keenetic RCI.
package openwrt

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os/exec"
	"strings"
)

const (
	// NFTTableName is the dedicated nftables inet table owned exclusively by Amnis.
	NFTTableName = "amnis"
	// DefaultBridge is the canonical OpenWrt LAN bridge interface.
	DefaultBridge = "br-lan"

	markMaskHex = "0xff"
	markClear   = "0xffffff00"
)

// Commander abstracts external command execution (nft, ubus, /etc/init.d/amnis) for hermetic testing.
type Commander interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
	RunStdin(ctx context.Context, stdin, name string, args ...string) ([]byte, error)
}

type realCommander struct{}

func (realCommander) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if err != nil {
		return out, fmt.Errorf("%s %s: %w (output: %s)", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return out, nil
}

func (realCommander) RunStdin(ctx context.Context, stdin, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = bytes.NewBufferString(stdin)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return out, fmt.Errorf("%s %s: %w (output: %s)", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return out, nil
}

func isValidNFTIdent(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isAlpha := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
		isDigit := c >= '0' && c <= '9'
		if i == 0 && !isAlpha {
			return false
		}
		if !isAlpha && !isDigit && c != '-' {
			return false
		}
	}
	return true
}

func isValidIfaceName(s string) bool {
	if s == "" || len(s) > 15 || s == "." || s == ".." || strings.Contains(s, "..") || s[0] == '-' || s[0] == '.' {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' || c == ':'
		if !ok {
			return false
		}
	}
	return true
}

func normalizeIPv4Entry(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", false
	}
	if strings.Contains(s, "/") {
		ip, ipNet, err := net.ParseCIDR(s)
		if err != nil || ip.To4() == nil {
			return "", false
		}
		ones, bits := ipNet.Mask.Size()
		if bits != 32 {
			return "", false
		}
		if ones == 32 {
			return ip.To4().String(), true
		}
		return ipNet.String(), true
	}
	ip := net.ParseIP(s)
	if ip == nil || ip.To4() == nil {
		return "", false
	}
	return ip.To4().String(), true
}
