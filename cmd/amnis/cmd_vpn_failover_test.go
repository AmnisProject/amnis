// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"os"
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

	// Normalize backup profile name without .conf suffix and fail fast when missing.
	vpnDir := filepath.Join(t.TempDir(), "vpn")
	if err := os.MkdirAll(vpnDir, 0o700); err != nil {
		t.Fatalf("mkdir vpn dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(vpnDir, "nl-exit-1-bak.conf"), []byte("[Interface]\n"), 0o600); err != nil {
		t.Fatalf("seed backup conf: %v", err)
	}
	if err := mgr.Update(func(c *config.AmnisConfig) error {
		c.Payload.VPNProfilesDir = vpnDir
		return nil
	}); err != nil {
		t.Fatalf("set vpn dir: %v", err)
	}
	if err := runVPNFailover([]string{
		"set", "--mode", "backup_profile", "--backup", "nl-exit-1-bak",
	}, mgr.Get(), mgr); err != nil {
		t.Fatalf("failover set without .conf failed: %v", err)
	}
	if got := mgr.Get().Connections[0].Failover.BackupProfile; got != "nl-exit-1-bak.conf" {
		t.Fatalf("BackupProfile = %q, want nl-exit-1-bak.conf", got)
	}
	if err := runVPNFailover([]string{
		"set", "--mode", "backup_profile", "--backup", "nonexistent",
	}, mgr.Get(), mgr); err == nil || !strings.Contains(err.Error(), "not found in store") {
		t.Fatalf("expected missing backup error, got %v", err)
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
