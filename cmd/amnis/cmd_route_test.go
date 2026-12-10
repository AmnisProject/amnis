// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/testutil/netstacktest"
)

func TestRunRouteAddDelAndAntiLockout(t *testing.T) {
	origLAN := localLANPrefixes
	t.Cleanup(func() { localLANPrefixes = origLAN })
	localLANPrefixes = func(string) []netip.Prefix {
		return []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")}
	}

	tmpCfg := filepath.Join(t.TempDir(), "amnis.json")
	mgr := config.NewManager(logger.NewDiscard()).WithPath(tmpCfg)
	if _, err := mgr.Load(""); err != nil {
		t.Fatalf("load default: %v", err)
	}

	// Lockout protection must reject overlapping LAN CIDR.
	if err := runRoute([]string{"add", "192.168.1.0/24"}, mgr.Get(), mgr); err == nil || !strings.Contains(err.Error(), "self-lockout") {
		t.Fatalf("expected lockout error, got %v", err)
	}

	// Valid remote RFC1918 CIDR succeeds and canonicalizes host bits.
	if err := runRoute([]string{"add", "10.50.1.9/16", "--route-id", "2", "--comment", "Office LAN"}, mgr.Get(), mgr); err != nil {
		t.Fatalf("route add failed: %v", err)
	}
	got := mgr.Get().Network.SiteToSiteSubnets
	if len(got) != 1 || got[0].CIDR != "10.50.0.0/16" || got[0].RouteID != 2 || got[0].Comment != "Office LAN" {
		t.Fatalf("unexpected persisted subnets: %+v", got)
	}

	// Duplicate CIDR must fail.
	if err := runRoute([]string{"add", "10.50.0.0/16"}, mgr.Get(), mgr); err == nil {
		t.Fatal("expected duplicate subnet error")
	}

	// Delete removes the route.
	if err := runRoute([]string{"del", "10.50.0.0/16"}, mgr.Get(), mgr); err != nil {
		t.Fatalf("route del failed: %v", err)
	}
	if len(mgr.Get().Network.SiteToSiteSubnets) != 0 {
		t.Fatalf("expected 0 subnets after del, got %+v", mgr.Get().Network.SiteToSiteSubnets)
	}
}

func TestApplySiteToSiteSubnetsFiltersLockout(t *testing.T) {
	origLAN := localLANPrefixes
	t.Cleanup(func() { localLANPrefixes = origLAN })
	localLANPrefixes = func(string) []netip.Prefix {
		return []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")}
	}

	cfg := config.Default()
	cfg.Network.SiteToSiteSubnets = []config.SubnetRoute{
		{CIDR: "10.50.0.0/16", RouteID: 2},
		{CIDR: "192.168.1.0/24", RouteID: 1}, // hand-edited unsafe route
	}
	nm := netstacktest.NewMockManager()
	applySiteToSiteSubnets(context.Background(), cfg, nm, logger.NewDiscard())

	if len(nm.FirewallMock.SubnetRules) != 1 {
		t.Fatalf("expected 1 safe subnet rule applied, got %+v", nm.FirewallMock.SubnetRules)
	}
	rule := nm.FirewallMock.SubnetRules[0]
	if rule.CIDR != "10.50.0.0/16" || rule.RouteID != 2 || rule.Fwmark != 0x65 {
		t.Errorf("unexpected applied rule: %+v", rule)
	}
}
