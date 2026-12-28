// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package config

import (
	"net/netip"
	"strings"
	"testing"
)

func TestNormalizeSubnetRoute(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		in        SubnetRoute
		wantCIDR  string
		wantRoute uint32
		wantErr   string
	}{
		{
			name:      "canonicalizes host bits and defaults route_id",
			in:        SubnetRoute{CIDR: " 10.50.1.7/16 ", Comment: " corp HQ "},
			wantCIDR:  "10.50.0.0/16",
			wantRoute: 1,
		},
		{
			name:      "accepts /32 host route on route 3",
			in:        SubnetRoute{CIDR: "192.168.99.10/32", RouteID: 3},
			wantCIDR:  "192.168.99.10/32",
			wantRoute: 3,
		},
		{
			name:    "rejects empty cidr",
			in:      SubnetRoute{},
			wantErr: "cannot be empty",
		},
		{
			name:    "rejects ipv6",
			in:      SubnetRoute{CIDR: "fd00::/64", RouteID: 1},
			wantErr: "IPv4 only",
		},
		{
			name:    "rejects too-broad prefix /4",
			in:      SubnetRoute{CIDR: "10.0.0.0/4", RouteID: 1},
			wantErr: "out of allowed range",
		},
		{
			name:    "rejects loopback",
			in:      SubnetRoute{CIDR: "127.0.0.0/8", RouteID: 1},
			wantErr: "reserved range",
		},
		{
			name:    "rejects multicast",
			in:      SubnetRoute{CIDR: "224.0.0.0/24", RouteID: 1},
			wantErr: "reserved range",
		},
		{
			name:    "rejects route_id > MaxRouteID",
			in:      SubnetRoute{CIDR: "10.20.0.0/16", RouteID: 17},
			wantErr: "exceeds maximum",
		},
		{
			name:    "rejects newline in comment",
			in:      SubnetRoute{CIDR: "10.20.0.0/16", RouteID: 1, Comment: "line1\nline2"},
			wantErr: "newlines",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := NormalizeSubnetRoute(tc.in)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want substring %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if got.CIDR != tc.wantCIDR || got.RouteID != tc.wantRoute {
				t.Errorf("got %+v, want CIDR=%q RouteID=%d", got, tc.wantCIDR, tc.wantRoute)
			}
		})
	}
}

func TestValidateSubnetRoutesDuplicates(t *testing.T) {
	t.Parallel()
	err := ValidateSubnetRoutes([]SubnetRoute{
		{CIDR: "10.50.0.1/24", RouteID: 1},
		{CIDR: "10.50.0.0/24", RouteID: 2},
	})
	if err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("expected duplicate error, got %v", err)
	}
}

func TestCheckSubnetLockoutAndFilter(t *testing.T) {
	t.Parallel()
	local := []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")}

	if err := CheckSubnetLockout("192.168.1.0/24", local); err == nil {
		t.Fatal("expected exact LAN overlap error")
	}
	if err := CheckSubnetLockout("192.168.0.0/16", local); err == nil {
		t.Fatal("expected supernet LAN overlap error")
	}
	if err := CheckSubnetLockout("192.168.1.128/25", local); err == nil {
		t.Fatal("expected subnet LAN overlap error")
	}
	if err := CheckSubnetLockout("192.168.99.0/24", local); err != nil {
		t.Fatalf("unexpected error for non-overlapping subnet: %v", err)
	}

	safe, skipped := FilterSafeSubnetRoutes([]SubnetRoute{
		{CIDR: "10.50.0.0/16", RouteID: 2},
		{CIDR: "192.168.1.0/24", RouteID: 1},
		{CIDR: "172.20.0.0/16", RouteID: 1},
	}, local)
	if len(safe) != 2 || len(skipped) != 1 || skipped[0].CIDR != "192.168.1.0/24" {
		t.Fatalf("FilterSafeSubnetRoutes got safe=%+v skipped=%+v", safe, skipped)
	}
}

func TestSubnetRoute_AllowInboundDefaultsTrueAndClones(t *testing.T) {
	t.Parallel()
	rDefault, err := NormalizeSubnetRoute(SubnetRoute{CIDR: "10.200.20.0/24"})
	if err != nil {
		t.Fatalf("NormalizeSubnetRoute: %v", err)
	}
	if !rDefault.IsInboundAllowed() {
		t.Fatal("expected AllowInbound to default to true when omitted")
	}

	rFalse, err := NormalizeSubnetRoute(SubnetRoute{CIDR: "10.8.1.0/24", AllowInbound: new(false)})
	if err != nil {
		t.Fatalf("NormalizeSubnetRoute(false): %v", err)
	}
	if rFalse.IsInboundAllowed() {
		t.Fatal("expected explicit AllowInbound=false to disable inbound")
	}

	cfg := Default()
	cfg.Network.SiteToSiteSubnets = []SubnetRoute{rFalse}
	cp := cfg.Clone()
	*cp.Network.SiteToSiteSubnets[0].AllowInbound = true
	if cfg.Network.SiteToSiteSubnets[0].IsInboundAllowed() {
		t.Fatal("Clone() aliased AllowInbound pointer")
	}
}
