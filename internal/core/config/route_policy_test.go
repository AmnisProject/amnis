// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package config

import "testing"

func TestResolveRoutePolicy(t *testing.T) {
	t.Parallel()

	p0 := ResolveRoutePolicy(0)
	p1 := ResolveRoutePolicy(1)
	if p0 != p1 {
		t.Fatalf("route 0 and 1 must match: %+v vs %+v", p0, p1)
	}
	if p1.TableID != DefaultTableID || p1.Fwmark != DefaultFwmark || p1.Priority != DefaultPBRPriority || p1.IPSetName != DefaultIPSetName {
		t.Fatalf("unexpected default route policy: %+v", p1)
	}

	p2 := ResolveRoutePolicy(2)
	if p2.TableID != 101 || p2.Fwmark != 0x65 || p2.Priority != 91 || p2.IPSetName != "amnis_unlock_2" {
		t.Fatalf("unexpected route 2 policy: %+v", p2)
	}

	pCap := ResolveRoutePolicy(99)
	if pCap.RouteID != MaxRouteID || pCap.TableID >= 255 || pCap.Fwmark > 0xff {
		t.Fatalf("expected route 99 clamped to MaxRouteID with kernel-safe values, got %+v", pCap)
	}
}

func TestActiveRoutePolicies_DeduplicatesAndSorts(t *testing.T) {
	t.Parallel()

	cfg := Default()
	cfg.Connections = []ActiveConnection{
		{ID: "nl", Profile: "nl.conf", RouteID: 1, Enabled: true},
		{ID: "de", Profile: "de.conf", RouteID: 3, Enabled: true},
		{ID: "off", Profile: "off.conf", RouteID: 5, Enabled: false},
	}
	cfg.ULM.Providers = append(cfg.ULM.Providers, ProviderConfig{ID: "corp", URL: "/opt/etc/amnis/corp.list", RouteID: 2})

	policies := ActiveRoutePolicies(cfg)
	if len(policies) != 3 {
		t.Fatalf("expected 3 active policies (1,2,3), got %+v", policies)
	}
	if policies[0].RouteID != 1 || policies[1].RouteID != 2 || policies[2].RouteID != 3 {
		t.Fatalf("unexpected sorted route IDs: %+v", policies)
	}
}
