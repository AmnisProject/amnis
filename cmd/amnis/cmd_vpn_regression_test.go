// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AmnisProject/amnis/internal/cli"
	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/diag"
	"github.com/AmnisProject/amnis/internal/core/supervisor"
	"github.com/AmnisProject/amnis/internal/core/vpn"
	"github.com/AmnisProject/amnis/internal/platform/keenetic/keeneticvpn"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/network"
	"github.com/AmnisProject/amnis/internal/platform/rci"
	"github.com/AmnisProject/amnis/internal/testutil/netstacktest"
	"github.com/AmnisProject/amnis/internal/testutil/rcitest"
)

const testValidAWG31INI = "[Interface]\nPrivateKey = dGVzdC1wcml2YXRlLWtleS1hd2czMS0wMDAwMDAwMDA=\nAddress = 10.8.1.2/32\nHeaderProtectionKey = dGVzdC1ocGsta2V5LWF3ZzMxLW1vZGVhLTAwMDAwMDA=\n[Peer]\nPublicKey = dGVzdC1wdWJsaWMta2V5LWF3ZzMxLTAwMDAwMDAwMDA=\nEndpoint = 198.51.100.10:51820\nAllowedIPs = 0.0.0.0/0\n"

func TestCmdVPN_ApplyHelpAndValidation_BUG02(t *testing.T) {
	tmp := t.TempDir()
	isolateServiceGlobals(t, tmp)

	l := logger.NewDiscard()
	mgr := config.NewManager(l).WithPath(filepath.Join(tmp, "amnis.json"))
	cfg, _ := mgr.Load("")
	store := vpn.NewStore(filepath.Join(tmp, "vpn"), network.NewAstGuard(l, network.NewDefaultPolicy()), l)

	if _, err := store.Add("awg-nl-prem", []byte(testValidAWG31INI)); err != nil {
		t.Fatalf("seed store: %v", err)
	}

	// --help must print usage and NEVER mutate amnis.json.
	if err := runVPN(context.Background(), []string{"apply", "--help"}, cfg, mgr, store, nil); err != nil {
		t.Fatalf("vpn apply --help returned error: %v", err)
	}
	if len(mgr.Get().Connections) != 0 {
		t.Fatalf("vpn apply --help mutated connections: %+v", mgr.Get().Connections)
	}

	// Unknown flag must fail without mutating amnis.json.
	if err := runVPN(context.Background(), []string{"apply", "--bogus"}, cfg, mgr, store, nil); err == nil {
		t.Fatal("expected unknown flag error")
	}

	// Non-existent profile must fail and list available profiles.
	if err := runVPN(context.Background(), []string{"apply", "missing-prof"}, cfg, mgr, store, nil); err == nil || !strings.Contains(err.Error(), "awg-nl-prem.conf") {
		t.Fatalf("expected error listing available profiles, got: %v", err)
	}

	// Name without ".conf" auto-matches stored profile cleanly without bogus Amnis_ interface.
	if err := runVPN(context.Background(), []string{"apply", "awg-nl-prem"}, cfg, mgr, store, nil); err != nil {
		t.Fatalf("vpn apply awg-nl-prem failed: %v", err)
	}
	conns := mgr.Get().Connections
	if len(conns) != 1 || conns[0].Profile != "awg-nl-prem.conf" || conns[0].Interface != "" || conns[0].RouteID != 1 {
		t.Fatalf("unexpected connection after apply: %+v", conns)
	}
}

func TestCmdVPN_SetAutoStartsStoppedDaemon_BUG03(t *testing.T) {
	tmp := t.TempDir()
	isolateServiceGlobals(t, tmp)
	if err := os.WriteFile(serviceScriptPath, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	var actions []string
	readyWaits := 0
	serviceRunner = func(_ string, args ...string) *exec.Cmd {
		if len(args) > 0 {
			actions = append(actions, args[0])
		}
		return exec.Command("sh", "-c", "true")
	}
	waitDaemonReady = func(context.Context, time.Duration) bool {
		readyWaits++
		return true
	}

	l := logger.NewDiscard()
	mgr := config.NewManager(l).WithPath(filepath.Join(tmp, "amnis.json"))
	cfg, _ := mgr.Load("")
	store := vpn.NewStore(filepath.Join(tmp, "vpn"), network.NewAstGuard(l, network.NewDefaultPolicy()), l)
	confPath := filepath.Join(tmp, "awg31.conf")
	_ = os.WriteFile(confPath, []byte(testValidAWG31INI), 0o600)

	if err := runVPN(context.Background(), []string{"set", confPath, "--backend", "userspace"}, cfg, mgr, store, nil); err != nil {
		t.Fatalf("vpn set failed: %v", err)
	}
	if len(actions) != 1 || actions[0] != "start" {
		t.Fatalf("expected service 'start' when daemon was stopped, got %v", actions)
	}
	if readyWaits != 1 {
		t.Fatalf("expected waitDaemonReady to be called once after start (BUG-14), got %d", readyWaits)
	}
}

func TestOpenWrtVPNDel_RemovesConnectionAndReloads_BUG07(t *testing.T) {
	tmp := t.TempDir()
	l := logger.NewDiscard()
	mgr := config.NewManager(l).WithPath(filepath.Join(tmp, "amnis.json"))
	cfg, _ := mgr.Load("")
	store := vpn.NewStore(filepath.Join(tmp, "vpn"), network.NewAstGuard(l, network.NewDefaultPolicy()), l)
	if _, err := store.Add("nl1", []byte(testValidAWG31INI)); err != nil {
		t.Fatal(err)
	}
	reloaded := 0
	onReload := func() { reloaded++ }

	if err := cli.RunVPNUserspace(context.Background(), []string{"apply", "nl1"}, cfg, mgr, store, l, onReload); err != nil {
		t.Fatalf("apply nl1 failed: %v", err)
	}
	if len(mgr.Get().Connections) != 1 || mgr.Get().Connections[0].Profile != "nl1.conf" {
		t.Fatalf("unexpected connections after apply: %+v", mgr.Get().Connections)
	}
	if err := cli.RunVPNUserspace(context.Background(), []string{"del", "nl1"}, mgr.Get(), mgr, store, l, onReload); err != nil {
		t.Fatalf("del nl1 failed: %v", err)
	}
	if len(mgr.Get().Connections) != 0 {
		t.Fatalf("expected deleted profile removed from connections, got %+v", mgr.Get().Connections)
	}
	if reloaded != 2 {
		t.Fatalf("expected 2 reloads (apply + del), got %d", reloaded)
	}
}

func TestDetectTunnelIface_NormalizesWireguardAndIgnoresBogusAmnis_BUG06(t *testing.T) {
	cfg := config.Default()
	cfg.Connections = []config.ActiveConnection{
		{ID: "default", Profile: "imported.conf", Interface: "Wireguard2", Enabled: true},
	}
	if got := diag.DetectTunnelIface(cfg); got != "nwg2" {
		t.Fatalf("expected nwg2 for Wireguard2, got %q", got)
	}

	cfg.Connections = []config.ActiveConnection{
		{ID: "default", Profile: "Wireguard0", Interface: "Amnis_legacy", Enabled: true},
	}
	if got := diag.DetectTunnelIface(cfg); got != "nwg0" {
		t.Fatalf("expected bogus Amnis_legacy skipped and Wireguard0 mapped to nwg0, got %q", got)
	}
}

func TestRegisterVPNPayloads_SweepsOrphanedNativeOnUserspaceSwitch_BUG05(t *testing.T) {
	tmp := t.TempDir()
	l := logger.NewDiscard()
	guard := network.NewAstGuard(l, network.NewDefaultPolicy())
	profilesDir := filepath.Join(tmp, "vpn")
	store := vpn.NewStore(profilesDir, guard, l)
	if _, err := store.Add("imported", []byte(testValidAWG31INI)); err != nil {
		t.Fatalf("seed profile: %v", err)
	}

	var deleted []string
	client := rcitest.NewMockClient()
	client.GetInterfacesFunc = func(_ context.Context) ([]rci.InterfaceStatus, error) {
		return []rci.InterfaceStatus{
			{ID: "Wireguard0", Type: keeneticvpn.TypeWireguard, Index: 0, Description: "User-WG"},
			{ID: "Wireguard1", Type: keeneticvpn.TypeWireguard, Index: 1, Description: keeneticvpn.AmnisVPNDescription + ":default"},
		}, nil
	}
	client.DeleteInterfaceFunc = func(_ context.Context, name string) error {
		deleted = append(deleted, name)
		return nil
	}

	cfg := config.Default()
	cfg.Payload.VPNProfilesDir = profilesDir
	cfg.Connections = []config.ActiveConnection{
		{ID: "default", Profile: "imported.conf", Backend: "userspace", RouteID: 1, Enabled: true},
	}

	orch := supervisor.NewManager(l, nil)
	iface := registerVPNPayloads(context.Background(), cfg, guard, l, client, netstacktest.NewMockManager(), orch)
	if iface != "awg0" {
		t.Fatalf("expected primary userspace iface awg0, got %q", iface)
	}
	if len(deleted) != 1 || deleted[0] != "Wireguard1" {
		t.Fatalf("expected orphaned Wireguard1 swept (preserving Wireguard0), got %v", deleted)
	}
}
