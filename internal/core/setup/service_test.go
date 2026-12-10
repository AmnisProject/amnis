// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package setup

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

func newTestConfigMgr(t *testing.T) *config.Manager {
	t.Helper()
	path := filepath.Join(t.TempDir(), "amnis.json")
	mgr := config.NewManager(logger.NewDiscard()).WithPath(path)
	if _, err := mgr.Load(""); err != nil {
		t.Fatalf("Load: %v", err)
	}
	return mgr
}

func TestValidatePlan(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		plan    *Plan
		wantErr bool
	}{
		{name: "nil plan", plan: nil, wantErr: true},
		{name: "deploy requires bridge", plan: &Plan{DeployRuntime: true}, wantErr: true},
		{name: "invalid local dns", plan: &Plan{Bridge: "br0", LocalDNSUpstream: "not-an-ip"}, wantErr: true},
		{name: "invalid relay", plan: &Plan{Bridge: "br0", Relay: &config.RelayConfig{Enabled: true, Host: "", Port: 0}}, wantErr: true},
		{name: "invalid webui port", plan: &Plan{Bridge: "br0", WebUI: &config.WebUIConfig{Enabled: true, Port: 80}}, wantErr: true},
		{name: "valid minimal", plan: &Plan{Bridge: "Bridge0", DeployRuntime: true, LocalDNSUpstream: "192.168.1.53:53"}, wantErr: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := ValidatePlan(tc.plan)
			if (err != nil) != tc.wantErr {
				t.Fatalf("ValidatePlan() err=%v, wantErr=%v", err, tc.wantErr)
			}
		})
	}
}

func TestServiceApply_PersistsAndDeploys(t *testing.T) {
	t.Parallel()

	mgr := newTestConfigMgr(t)
	envFile := filepath.Join(t.TempDir(), "amnis.env")

	var gotHook HookSpec
	var initCalled, startCalled bool
	syncedBuiltins := make(map[string]bool)

	svc := NewService(Deps{
		ConfigMgr: mgr,
		EnvPath:   envFile,
		InstallHook: func(_ context.Context, spec HookSpec) error {
			gotHook = spec
			return nil
		},
		DeployInit: func(context.Context) error {
			initCalled = true
			return nil
		},
		SyncBuiltin: func(_ context.Context, id string) error {
			syncedBuiltins[id] = true
			return nil
		},
		StartService: func(context.Context) error {
			startCalled = true
			return nil
		},
	})

	plan := &Plan{
		Bridge:           "Bridge2",
		VPNProfile:       "Wireguard0",
		ULMProviderIDs:   []string{"amnis-ai-dev", "amnis-ru-bypass", "itdog-inside"},
		DisableIPv6:      true,
		ForceDoH:         true,
		LocalDNSUpstream: "127.0.0.1:5354",
		WebUI:            &config.WebUIConfig{Enabled: true, Port: 9780},
		DeployRuntime:    true,
		StartService:     true,
	}

	res, err := svc.Apply(context.Background(), plan)
	if err != nil {
		t.Fatalf("Apply() error = %v", err)
	}
	if res.Bridge != "br2" || res.VPNIface != "nwg0" || res.ActiveLists != 3 || !res.WebUIEnabled {
		t.Fatalf("unexpected result: %+v", res)
	}
	if !initCalled || !startCalled {
		t.Fatalf("expected init and start callbacks to run (init=%v start=%v)", initCalled, startCalled)
	}
	if gotHook.Bridge != "br2" || gotHook.VPNIface != "nwg0" || gotHook.Port != config.DefaultListenPort {
		t.Fatalf("unexpected hook spec: %+v", gotHook)
	}
	if !syncedBuiltins["amnis-ai-dev"] || !syncedBuiltins["amnis-ru-bypass"] || syncedBuiltins["itdog-inside"] {
		t.Fatalf("unexpected builtin syncs: %+v", syncedBuiltins)
	}
	if _, err := os.Stat(envFile); err != nil {
		t.Fatalf("expected env file written: %v", err)
	}

	cfg := mgr.Get()
	if !cfg.WebUI.Enabled || cfg.WebUI.Port != 9780 {
		t.Fatalf("expected WebUI config persisted, got %+v", cfg.WebUI)
	}
	if len(cfg.Connections) != 1 || cfg.Connections[0].Interface != "nwg0" {
		t.Fatalf("expected inferred nwg0 connection, got %+v", cfg.Connections)
	}
}

func TestInferSystemTunnelIface(t *testing.T) {
	t.Parallel()
	cases := []struct {
		profile string
		want    string
	}{
		{"nwg0", "nwg0"},
		{"nwg12", "nwg12"},
		{"awg0", "awg0"},
		{"awg3", "awg3"},
		{"Wireguard0", "nwg0"},
		{"Wireguard2", "nwg2"},
		{"awg31.conf", ""},
		{"awg-home.conf", ""},
		{"nwg0.conf", ""},
		{"Wireguard0.conf", ""},
		{"Wireguard-backup", ""},
		{"awg", ""},
		{"nwg", ""},
		{"lab-peer.conf", ""},
		{"", ""},
	}
	for _, tc := range cases {
		if got := InferSystemTunnelIface(tc.profile); got != tc.want {
			t.Errorf("InferSystemTunnelIface(%q) = %q, want %q", tc.profile, got, tc.want)
		}
	}
}
