// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package tui

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/platform/keenetic"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

func newLoadedManager(t *testing.T) *config.Manager {
	t.Helper()
	mgr := config.NewManager(logger.NewDiscard())
	dir := t.TempDir()
	path := filepath.Join(dir, "amnis.json")
	mgr.WithPath(path)
	if err := os.WriteFile(path, []byte(`{"version":1,"network":{"anchor_interface":"br0"},"dns":{"mode":"standalone","listen_port":9753},"ulm":{},"active_connections":[],"payload":{}}`), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	if _, err := mgr.Load(path); err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	return mgr
}

func TestRunPresetSetup_HonorsDisableIPv6FalseAndCustomPort(t *testing.T) {
	t.Parallel()

	mgr := newLoadedManager(t)
	_ = mgr.Update(func(c *config.AmnisConfig) error {
		c.DNS.ListenPort = 9853
		return nil
	})
	disableIPv6 := false
	forceDoH := false
	preset := &SetupPreset{
		Bridge:           "Bridge2",
		VPNProfile:       "sample.conf",
		ULMProviders:     []string{"antifilter-community"},
		DisableIPv6:      &disableIPv6,
		ForceDoH:         &forceDoH,
		LocalDNSUpstream: "192.168.1.53:53",
	}

	var gotHook keenetic.HookConfig
	envFile := filepath.Join(t.TempDir(), "amnis.env")
	deps := withSetupDeps(
		func(_ context.Context, hc keenetic.HookConfig) error {
			gotHook = hc
			return nil
		},
		func(context.Context) error { return nil },
		envFile,
	)

	if err := runPresetSetup(context.Background(), preset, mgr, logger.NewDiscard(), deps); err != nil {
		t.Fatalf("runPresetSetup() error = %v", err)
	}

	cfg := mgr.Get()
	if cfg.Network.AnchorInterface != "br2" {
		t.Errorf("AnchorInterface = %q, want br2", cfg.Network.AnchorInterface)
	}
	if cfg.Network.DisableIPv6 {
		t.Error("expected DisableIPv6=false to be honored")
	}
	if cfg.DNS.ForceDoH {
		t.Error("expected ForceDoH=false to be honored")
	}
	if cfg.DNS.LocalUpstream != "192.168.1.53:53" {
		t.Errorf("LocalUpstream = %q, want 192.168.1.53:53", cfg.DNS.LocalUpstream)
	}
	if gotHook.Port != 9853 || gotHook.Bridge != "br2" {
		t.Errorf("unexpected hook config: %+v", gotHook)
	}
	if _, err := os.Stat(envFile); err != nil {
		t.Errorf("expected amnis.env created at %s: %v", envFile, err)
	}
}

func TestLoadPresetFromFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "preset.json")
	if err := os.WriteFile(path, []byte(`{"bridge":"br0","disable_ipv6":false}`), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	preset, err := LoadPresetFromFile(path)
	if err != nil {
		t.Fatalf("LoadPresetFromFile: %v", err)
	}
	if preset.Bridge != "br0" || preset.DisableIPv6 == nil || *preset.DisableIPv6 {
		t.Fatalf("unexpected preset: %+v", preset)
	}
}

func TestRunPresetSetup_DeploysBuiltInCatalogLists(t *testing.T) {
	t.Parallel()

	mgr := newLoadedManager(t)
	preset := &SetupPreset{
		Bridge:       "Bridge0",
		VPNProfile:   "edge.conf",
		VPNRelay:     "203.0.113.50:62000",
		ULMProviders: []string{"itdog-inside", "amnis-ai-dev", "amnis-youtube", "amnis-telegram", "amnis-ru-bypass"},
	}

	deployed := make(map[string]bool)
	deps := withSetupDeps(
		func(context.Context, keenetic.HookConfig) error { return nil },
		func(context.Context) error { return nil },
		filepath.Join(t.TempDir(), "amnis.env"),
	)
	deps.builtinDeploy = func(_ context.Context, id string) error {
		deployed[id] = true
		return nil
	}

	if err := runPresetSetup(context.Background(), preset, mgr, logger.NewDiscard(), deps); err != nil {
		t.Fatalf("runPresetSetup() error = %v", err)
	}
	for _, wantID := range []string{"amnis-ai-dev", "amnis-youtube", "amnis-telegram", "amnis-ru-bypass"} {
		if !deployed[wantID] {
			t.Errorf("expected builtinDeploy(%q) to be invoked", wantID)
		}
	}
	if deployed["itdog-inside"] {
		t.Error("external list itdog-inside must not invoke builtinDeploy")
	}

	cfg := mgr.Get()
	if len(cfg.ULM.Providers) != 5 {
		t.Fatalf("expected 5 ULM providers, got %+v", cfg.ULM.Providers)
	}
	if cfg.ULM.Providers[4].ID != "amnis-ru-bypass" || cfg.ULM.Providers[4].RouteID != 0 {
		t.Errorf("expected amnis-ru-bypass with route_id=0, got %+v", cfg.ULM.Providers[4])
	}
	if len(cfg.Connections) != 1 || cfg.Connections[0].Relay == nil || cfg.Connections[0].Relay.Endpoint() != "203.0.113.50:62000" {
		t.Errorf("expected preset VPNRelay persisted, got %+v", cfg.Connections)
	}
}

func TestRunPresetSetup_SystemTunnelInfersKernelInterface(t *testing.T) {
	t.Parallel()

	mgr := newLoadedManager(t)
	preset := &SetupPreset{
		Bridge:           "Bridge0",
		VPNProfile:       "Wireguard0",
		ULMProviders:     []string{"amnis-ai-dev"},
		LocalDNSUpstream: "192.168.1.50:53",
	}

	var gotHook keenetic.HookConfig
	deps := withSetupDeps(
		func(_ context.Context, hc keenetic.HookConfig) error {
			gotHook = hc
			return nil
		},
		func(context.Context) error { return nil },
		filepath.Join(t.TempDir(), "amnis.env"),
	)
	deps.builtinDeploy = func(context.Context, string) error { return nil }

	if err := runPresetSetup(context.Background(), preset, mgr, logger.NewDiscard(), deps); err != nil {
		t.Fatalf("runPresetSetup() error = %v", err)
	}

	cfg := mgr.Get()
	if len(cfg.Connections) != 1 || cfg.Connections[0].Interface != "nwg0" {
		t.Errorf("expected inferred interface nwg0, got %+v", cfg.Connections)
	}
	if gotHook.VPNIface != "nwg0" {
		t.Errorf("expected HookConfig.VPNIface=nwg0, got %q", gotHook.VPNIface)
	}
}
