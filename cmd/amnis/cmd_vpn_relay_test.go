// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/vpn"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/network"
)

func TestCmdVPNRelay_Lifecycle(t *testing.T) {
	t.Parallel()
	l := logger.NewDiscard()
	cfgPath := filepath.Join(t.TempDir(), "amnis.json")
	mgr := config.NewManager(l).WithPath(cfgPath)
	if _, err := mgr.Load(""); err != nil {
		t.Fatalf("Load config: %v", err)
	}
	if err := mgr.Update(func(c *config.AmnisConfig) error {
		c.Connections = []config.ActiveConnection{
			{ID: "default", Profile: "edge.conf", RouteID: 1, Enabled: true},
		}
		return nil
	}); err != nil {
		t.Fatalf("seed connection: %v", err)
	}

	if err := runVPNRelay([]string{"set", "203.0.113.50:62000"}, mgr); err != nil {
		t.Fatalf("relay set failed: %v", err)
	}
	got := mgr.Get().Connections[0].Relay
	if got == nil || !got.Enabled || got.Endpoint() != "203.0.113.50:62000" {
		t.Fatalf("expected enabled relay 203.0.113.50:62000, got %+v", got)
	}

	if err := runVPNRelay([]string{"off"}, mgr); err != nil {
		t.Fatalf("relay off failed: %v", err)
	}
	got = mgr.Get().Connections[0].Relay
	if got == nil || got.Enabled || got.Endpoint() != "203.0.113.50:62000" {
		t.Fatalf("expected disabled relay preserving endpoint, got %+v", got)
	}

	if err := runVPNRelay([]string{"on"}, mgr); err != nil {
		t.Fatalf("relay on failed: %v", err)
	}
	if !mgr.Get().Connections[0].Relay.Enabled {
		t.Fatal("expected relay enabled after 'on'")
	}

	if err := runVPNRelay([]string{"clear"}, mgr); err != nil {
		t.Fatalf("relay clear failed: %v", err)
	}
	if mgr.Get().Connections[0].Relay != nil {
		t.Fatalf("expected nil relay after clear, got %+v", mgr.Get().Connections[0].Relay)
	}

	if err := runVPNRelay([]string{"on"}, mgr); err == nil {
		t.Fatal("expected error enabling relay when none is configured")
	}
}

func TestCmdVPNSet_WithRelayFlag(t *testing.T) {
	t.Parallel()
	l := logger.NewDiscard()
	cfgPath := filepath.Join(t.TempDir(), "amnis.json")
	mgr := config.NewManager(l).WithPath(cfgPath)
	if _, err := mgr.Load(""); err != nil {
		t.Fatalf("Load config: %v", err)
	}
	guard := network.NewAstGuard(l, network.NewDefaultPolicy())
	store := vpn.NewStore(t.TempDir(), guard, l)

	validINI := "[Interface]\nPrivateKey = dGVzdC1wcml2YXRlLWtleS1hd2czMS0wMDAwMDAwMDA=\nAddress = 10.8.1.2/32\nHeaderProtectionKey = dGVzdC1ocGsta2V5LWF3ZzMxLW1vZGVhLTAwMDAwMDA=\n[Peer]\nPublicKey = dGVzdC1wdWJsaWMta2V5LWF3ZzMxLTAwMDAwMDAwMDA=\nEndpoint = 198.51.100.10:51820\nAllowedIPs = 0.0.0.0/0\n"

	if err := runVPN(context.Background(), []string{"set", validINI, "--relay", "203.0.113.50:62000"}, mgr.Get(), mgr, store, nil); err != nil {
		t.Fatalf("vpn set --relay failed: %v", err)
	}
	conns := mgr.Get().Connections
	if len(conns) != 1 || conns[0].Relay == nil || !conns[0].Relay.Enabled || conns[0].Relay.Endpoint() != "203.0.113.50:62000" {
		t.Fatalf("expected active connection with relay 203.0.113.50:62000, got %+v", conns)
	}
}
