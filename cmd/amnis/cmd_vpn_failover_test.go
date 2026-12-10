// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

func TestRunVPNFailoverCLI(t *testing.T) {
	tmpCfg := filepath.Join(t.TempDir(), "amnis.json")
	mgr := config.NewManager(logger.NewDiscard()).WithPath(tmpCfg)
	if _, err := mgr.Load(""); err != nil {
		t.Fatalf("load default: %v", err)
	}
	if err := mgr.Update(func(c *config.AmnisConfig) error {
		c.Connections = []config.ActiveConnection{{
			ID:      "default",
			Profile: "primary.conf",
			RouteID: 1,
			Enabled: true,
			Relay:   &config.RelayConfig{Enabled: false, Host: "198.51.100.20", Port: 443},
		}}
		return nil
	}); err != nil {
		t.Fatalf("seed connection: %v", err)
	}

	// Set relay_fallback mode with auto-failback.
	if err := runVPNFailover([]string{
		"set", "--mode", "relay_fallback", "--threshold", "4", "--cooldown", "90", "--auto-failback",
	}, mgr.Get(), mgr); err != nil {
		t.Fatalf("failover set failed: %v", err)
	}
	fo := mgr.Get().Connections[0].Failover
	if fo == nil || !fo.Enabled || fo.Mode != config.FailoverModeRelayFallback || fo.FailThreshold != 4 || fo.CooldownSec != 90 || !fo.AutoFailback {
		t.Fatalf("unexpected failover config: %+v", fo)
	}

	// Reject backup_profile matching primary.
	if err := runVPNFailover([]string{
		"set", "--mode", "backup_profile", "--backup", "primary.conf",
	}, mgr.Get(), mgr); err == nil || !strings.Contains(err.Error(), "cannot match primary") {
		t.Fatalf("expected primary match error, got %v", err)
	}

	// Disable and clear.
	if err := runVPNFailover([]string{"off"}, mgr.Get(), mgr); err != nil {
		t.Fatalf("failover off failed: %v", err)
	}
	if mgr.Get().Connections[0].Failover.Enabled {
		t.Fatal("expected failover disabled")
	}
	if err := runVPNFailover([]string{"clear"}, mgr.Get(), mgr); err != nil {
		t.Fatalf("failover clear failed: %v", err)
	}
	if mgr.Get().Connections[0].Failover != nil {
		t.Fatal("expected failover cleared to nil")
	}
}
