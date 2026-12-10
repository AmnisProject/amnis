// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package config

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	// FailoverModeRelayFallback toggles between Direct and Relay endpoints on the primary profile.
	FailoverModeRelayFallback = "relay_fallback"
	// FailoverModeBackupProfile switches from the primary profile to BackupProfile.
	FailoverModeBackupProfile = "backup_profile"
	// FailoverModeBoth tries Relay/Direct toggle first and falls back to BackupProfile next.
	FailoverModeBoth = "both"

	// DefaultFailoverThreshold is the default consecutive failed probes before failover triggers.
	DefaultFailoverThreshold = 3
	// DefaultFailoverCooldownSec is the default minimum wait between failover switches (anti-flap).
	DefaultFailoverCooldownSec = 180
	// DefaultFailbackIntervalSec is the default interval before probing Primary for automatic failback.
	DefaultFailbackIntervalSec = 600
)

// FailoverConfig configures non-destructive automatic VPN endpoint / profile failover.
type FailoverConfig struct {
	Enabled             bool   `json:"enabled"`
	Mode                string `json:"mode,omitempty"`
	BackupProfile       string `json:"backup_profile,omitempty"`
	FailThreshold       int    `json:"fail_threshold,omitempty"`
	CooldownSec         int    `json:"cooldown_sec,omitempty"`
	AutoFailback        bool   `json:"auto_failback,omitempty"`
	FailbackIntervalSec int    `json:"failback_interval_sec,omitempty"`
}

// EffectiveMode returns the normalized failover mode (defaulting to relay_fallback).
func (f *FailoverConfig) EffectiveMode() string {
	if f == nil {
		return ""
	}
	m := strings.ToLower(strings.TrimSpace(f.Mode))
	if m == "" {
		return FailoverModeRelayFallback
	}
	return m
}

// EffectiveThreshold returns the bounded consecutive probe failure threshold.
func (f *FailoverConfig) EffectiveThreshold() int {
	if f == nil || f.FailThreshold <= 0 {
		return DefaultFailoverThreshold
	}
	return f.FailThreshold
}

// EffectiveCooldown returns the anti-flap cooldown duration between failover switches.
func (f *FailoverConfig) EffectiveCooldown() time.Duration {
	if f == nil || f.CooldownSec <= 0 {
		return time.Duration(DefaultFailoverCooldownSec) * time.Second
	}
	return time.Duration(f.CooldownSec) * time.Second
}

// EffectiveFailbackInterval returns the interval before attempting automatic failback to primary.
func (f *FailoverConfig) EffectiveFailbackInterval() time.Duration {
	if f == nil || f.FailbackIntervalSec <= 0 {
		return time.Duration(DefaultFailbackIntervalSec) * time.Second
	}
	return time.Duration(f.FailbackIntervalSec) * time.Second
}

// Validate checks failover settings against the connection's primary profile and relay config.
func (f *FailoverConfig) Validate(primaryProfile string, relay *RelayConfig) error {
	if f == nil {
		return nil
	}
	mode := f.EffectiveMode()
	switch mode {
	case FailoverModeRelayFallback, FailoverModeBackupProfile, FailoverModeBoth:
	default:
		return fmt.Errorf("config: invalid failover mode %q (expected %s|%s|%s)",
			f.Mode, FailoverModeRelayFallback, FailoverModeBackupProfile, FailoverModeBoth)
	}
	if f.FailThreshold < 0 || f.FailThreshold > 20 {
		return fmt.Errorf("config: failover fail_threshold %d out of range 1..20", f.FailThreshold)
	}
	if f.CooldownSec < 0 || f.CooldownSec > 3600 {
		return fmt.Errorf("config: failover cooldown_sec %d out of range 10..3600", f.CooldownSec)
	}
	if f.CooldownSec > 0 && f.CooldownSec < 10 {
		return fmt.Errorf("config: failover cooldown_sec %d must be at least 10s", f.CooldownSec)
	}
	if f.FailbackIntervalSec < 0 || f.FailbackIntervalSec > 86400 {
		return fmt.Errorf("config: failover failback_interval_sec %d out of range 60..86400", f.FailbackIntervalSec)
	}
	if f.FailbackIntervalSec > 0 && f.FailbackIntervalSec < 60 {
		return fmt.Errorf("config: failover failback_interval_sec %d must be at least 60s", f.FailbackIntervalSec)
	}

	backup := strings.TrimSpace(f.BackupProfile)
	if strings.ContainsAny(backup, "/\\") || strings.Contains(backup, "..") {
		return fmt.Errorf("config: invalid backup_profile %q", f.BackupProfile)
	}
	if backup != "" && strings.EqualFold(backup, strings.TrimSpace(primaryProfile)) {
		return errors.New("config: failover backup_profile cannot match primary profile")
	}

	if !f.Enabled {
		return nil
	}
	if mode == FailoverModeBackupProfile && backup == "" {
		return errors.New("config: failover mode backup_profile requires backup_profile")
	}
	if mode == FailoverModeRelayFallback && (relay == nil || relay.Endpoint() == "") {
		return errors.New("config: failover mode relay_fallback requires a configured relay host:port")
	}
	if mode == FailoverModeBoth && backup == "" && (relay == nil || relay.Endpoint() == "") {
		return errors.New("config: failover mode both requires relay host:port and/or backup_profile")
	}
	return nil
}
