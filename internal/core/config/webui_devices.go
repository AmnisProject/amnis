// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package config

import (
	"errors"
	"fmt"
	"net"
	"strings"
)

// WebUI and per-device routing defaults.
const (
	DefaultWebUIPort            = 9780
	DefaultWebUISessionTTLHours = 168

	DeviceModeSplit   = "split"
	DeviceModeFullVPN = "full_vpn"
	DeviceModeDirect  = "direct"
)

// WebUIConfig controls the optional LAN-only Control API and embedded Svelte 5 SPA.
// When Enabled is false (default), zero HTTP sockets, goroutines, or event buffers are started.
type WebUIConfig struct {
	Enabled         bool   `json:"enabled"`
	BindInterface   string `json:"bind_interface,omitempty"`
	Port            int    `json:"port,omitempty"`
	PasswordHash    string `json:"password_hash,omitempty"`
	SessionTTLHours int    `json:"session_ttl_hours,omitempty"`
}

// EffectivePort returns the configured port or DefaultWebUIPort when unset.
func (w WebUIConfig) EffectivePort() int {
	if w.Port > 0 {
		return w.Port
	}
	return DefaultWebUIPort
}

// EffectiveSessionTTLHours returns the session TTL in hours or DefaultWebUISessionTTLHours when unset.
func (w WebUIConfig) EffectiveSessionTTLHours() int {
	if w.SessionTTLHours > 0 {
		return w.SessionTTLHours
	}
	return DefaultWebUISessionTTLHours
}

// Validate checks WebUI listen port and session TTL bounds.
func (w WebUIConfig) Validate() error {
	if w.Port != 0 && (w.Port < 1024 || w.Port > 65535) {
		return fmt.Errorf("config: invalid webui port %d (expected 1024..65535)", w.Port)
	}
	if w.SessionTTLHours < 0 || w.SessionTTLHours > 24*365 {
		return fmt.Errorf("config: invalid webui session_ttl_hours %d", w.SessionTTLHours)
	}
	return nil
}

// DevicePolicy defines a per-device MAC routing override on the LAN segment.
type DevicePolicy struct {
	MAC     string `json:"mac"`
	Name    string `json:"name,omitempty"`
	Mode    string `json:"mode"`
	RouteID uint32 `json:"route_id,omitempty"`
}

// NormalizeMAC parses and formats a MAC address as lowercase colon-separated 6-byte hex.
func NormalizeMAC(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("config: device MAC cannot be empty")
	}
	hw, err := net.ParseMAC(trimmed)
	if err != nil || len(hw) != 6 {
		return "", fmt.Errorf("config: invalid device MAC %q", raw)
	}
	return strings.ToLower(hw.String()), nil
}

// Validate checks device MAC syntax, policy mode, and optional RouteID bounds.
func (d DevicePolicy) Validate() error {
	if _, err := NormalizeMAC(d.MAC); err != nil {
		return err
	}
	switch d.Mode {
	case DeviceModeSplit, DeviceModeDirect:
		return nil
	case DeviceModeFullVPN:
		if d.RouteID > MaxRouteID {
			return fmt.Errorf("config: device %s invalid route_id %d (max %d)", d.MAC, d.RouteID, MaxRouteID)
		}
		return nil
	default:
		return fmt.Errorf("config: device %s invalid mode %q (expected split|full_vpn|direct)", d.MAC, d.Mode)
	}
}

// ValidateDevicePolicies verifies all device policies and rejects duplicate MAC addresses.
func ValidateDevicePolicies(devices []DevicePolicy) error {
	seen := make(map[string]struct{}, len(devices))
	for _, dev := range devices {
		if err := dev.Validate(); err != nil {
			return err
		}
		norm, _ := NormalizeMAC(dev.MAC)
		if _, dup := seen[norm]; dup {
			return fmt.Errorf("config: duplicate device policy for MAC %s", norm)
		}
		seen[norm] = struct{}{}
	}
	return nil
}
