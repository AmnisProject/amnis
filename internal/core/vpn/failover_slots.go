// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"errors"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/pkg/parsers"
)

// ErrFailoverTargetUnsupported is returned when failover is requested on a backend that cannot swap endpoints.
var ErrFailoverTargetUnsupported = errors.New("vpn-failover: target backend does not support dynamic failover")

// FailoverSlot represents a single candidate path (primary, relay/direct fallback, or backup profile).
type FailoverSlot struct {
	Kind     string // "primary_direct" | "primary_relay" | "relay_fallback" | "direct_fallback" | "backup_profile"
	Profile  string
	Endpoint string
	Config   *parsers.TransportConfig
}

// FailoverState exposes the live in-memory failover status for CLI and Control API.
type FailoverState struct {
	Enabled             bool      `json:"enabled"`
	Mode                string    `json:"mode,omitempty"`
	ActiveKind          string    `json:"active_kind,omitempty"`
	ActiveProfile       string    `json:"active_profile,omitempty"`
	ActiveEndpoint      string    `json:"active_endpoint,omitempty"`
	FailoverActive      bool      `json:"failover_active"`
	SlotsCount          int       `json:"slots_count"`
	SwitchCount         int       `json:"switch_count"`
	ConsecutiveFailures int       `json:"consecutive_failures"`
	LastSwitchAt        time.Time `json:"last_switch_at,omitempty"`
	LastReason          string    `json:"last_reason,omitempty"`
}

// BuildFailoverSlots constructs the ordered, non-destructive candidate chain for a connection.
func BuildFailoverSlots(conn *config.ActiveConnection, primaryCfg, backupCfg *parsers.TransportConfig) []FailoverSlot {
	if conn == nil || primaryCfg == nil {
		return nil
	}
	slots := make([]FailoverSlot, 0, 3)

	primaryEff, err := EffectiveTransportConfig(primaryCfg, conn.Relay)
	if err != nil {
		primaryEff = primaryCfg
	}
	primaryKind := "primary_direct"
	if conn.Relay != nil && conn.Relay.Enabled && conn.Relay.Endpoint() != "" {
		primaryKind = "primary_relay"
	}
	slots = append(slots, FailoverSlot{
		Kind:     primaryKind,
		Profile:  conn.Profile,
		Endpoint: primaryEff.Endpoint,
		Config:   primaryEff,
	})

	if conn.Failover == nil || !conn.Failover.Enabled {
		return slots
	}

	mode := conn.Failover.EffectiveMode()
	if (mode == config.FailoverModeRelayFallback || mode == config.FailoverModeBoth) &&
		conn.Relay != nil && conn.Relay.Endpoint() != "" {
		if primaryKind == "primary_direct" {
			relayOn := *conn.Relay
			relayOn.Enabled = true
			if rCfg, rErr := EffectiveTransportConfig(primaryCfg, &relayOn); rErr == nil {
				slots = append(slots, FailoverSlot{
					Kind:     "relay_fallback",
					Profile:  conn.Profile,
					Endpoint: rCfg.Endpoint,
					Config:   rCfg,
				})
			}
		} else {
			directCopy := *primaryCfg
			slots = append(slots, FailoverSlot{
				Kind:     "direct_fallback",
				Profile:  conn.Profile,
				Endpoint: directCopy.Endpoint,
				Config:   &directCopy,
			})
		}
	}

	if (mode == config.FailoverModeBackupProfile || mode == config.FailoverModeBoth) && backupCfg != nil {
		cp := *backupCfg
		slots = append(slots, FailoverSlot{
			Kind:     "backup_profile",
			Profile:  conn.Failover.BackupProfile,
			Endpoint: cp.Endpoint,
			Config:   &cp,
		})
	}
	return slots
}

// State returns a thread-safe snapshot of the failover controller state.
func (c *FailoverController) State() FailoverState {
	if c == nil {
		return FailoverState{}
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	st := FailoverState{
		Enabled:             c.cfg.Enabled,
		Mode:                c.cfg.EffectiveMode(),
		FailoverActive:      c.activeIdx != 0,
		SlotsCount:          len(c.slots),
		SwitchCount:         c.switchCount,
		ConsecutiveFailures: c.consecutiveFailures,
		LastSwitchAt:        c.lastSwitchAt,
		LastReason:          c.lastReason,
	}
	if c.activeIdx >= 0 && c.activeIdx < len(c.slots) {
		active := c.slots[c.activeIdx]
		st.ActiveKind = active.Kind
		st.ActiveProfile = active.Profile
		st.ActiveEndpoint = active.Endpoint
	}
	return st
}

func (c *FailoverController) now() time.Time {
	if c.nowFn != nil {
		return c.nowFn()
	}
	return time.Now()
}
