// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"context"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/dns"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/testutil/netstacktest"
)

func TestRunDNSAndRoute_SharedCLI(t *testing.T) {
	t.Parallel()

	l := logger.NewDiscard()
	mgr := config.NewManager(l).WithPath(filepath.Join(t.TempDir(), "amnis.json"))
	if _, err := mgr.Load(""); err != nil {
		t.Fatalf("load config: %v", err)
	}

	reloads := 0
	onReload := func() { reloads++ }

	if err := RunDNS([]string{"quic", "on"}, mgr.Get(), mgr, onReload); err != nil {
		t.Fatalf("dns quic on: %v", err)
	}
	if !mgr.Get().Network.BlockQUIC {
		t.Fatal("expected BlockQUIC=true")
	}
	if err := RunDNS([]string{"zone", "add", "lan.corp", "10.77.0.1"}, mgr.Get(), mgr, onReload); err != nil {
		t.Fatalf("dns zone add: %v", err)
	}

	localLAN := func(string) []netip.Prefix {
		return []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")}
	}
	if err := RunRoute([]string{"add", "192.168.1.0/24"}, mgr.Get(), mgr, localLAN, onReload); err == nil || !strings.Contains(err.Error(), "self-lockout") {
		t.Fatalf("expected anti-lockout error, got %v", err)
	}
	if err := RunRoute([]string{"add", "10.77.0.0/24", "--route-id", "1"}, mgr.Get(), mgr, localLAN, onReload); err != nil {
		t.Fatalf("route add: %v", err)
	}
	if reloads != 3 {
		t.Fatalf("expected 3 reload callbacks, got %d", reloads)
	}

	nm := netstacktest.NewMockManager()
	ApplyRouteMangleRules(context.Background(), mgr.Get(), nm, localLAN, l)
	if len(nm.FirewallMock.SubnetRules) != 1 || nm.FirewallMock.SubnetRules[0].CIDR != "10.77.0.0/24" {
		t.Fatalf("unexpected applied subnet rules: %+v", nm.FirewallMock.SubnetRules)
	}
}

func TestConfigureDNSBridge_AndTelemetryProvider(t *testing.T) {
	t.Parallel()

	cfg := config.Default()
	cfg.DNS.ForceDoH = true
	cfg.DNS.BuiltInDoH = false
	cfg.DNS.LocalUpstream = ""

	b := dns.NewAmnisDNSBridge(nil, nil, logger.NewDiscard())
	ConfigureDNSBridge(b, cfg, 9753, true)
	if prov := NewDNSTelemetryProvider(b); prov == nil {
		t.Fatal("expected non-nil DNS telemetry provider")
	}
}

func TestConfirmDestructive_AutoYes(t *testing.T) {
	t.Parallel()

	ok, err := ConfirmDestructive("Proceed?", true)
	if err != nil || !ok {
		t.Fatalf("ConfirmDestructive(autoYes=true) = (%v, %v), want (true, nil)", ok, err)
	}
}
