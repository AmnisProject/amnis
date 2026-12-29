// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package ulm

import "testing"

func TestL3Engine_RejectsBroadOverlappingReservedPrefixes_M2(t *testing.T) {
	t.Parallel()
	eng := NewL3Engine()

	// /8 ranges whose network IP is technically public but which overlap RFC1918, CGNAT, or link-local.
	for _, cidr := range []string{
		"169.0.0.0/8",
		"100.0.0.0/8",
		"172.0.0.0/8",
		"192.0.0.0/8",
		"0.0.0.0/8",
	} {
		if err := eng.Add(cidr, RouteID(1)); err == nil {
			t.Errorf("expected L3Engine to reject overlapping reserved prefix %s", cidr)
		}
	}

	// Valid public /24 must still succeed.
	if err := eng.Add("198.51.100.0/24", RouteID(1)); err != nil {
		t.Fatalf("expected valid public prefix accepted, got: %v", err)
	}

	// Leading dot in dnsmasq address=/.example.com/ must be trimmed.
	got, ok := parseDnsmasqLine("address=/.example.com/127.0.0.1")
	if !ok || got != "example.com" {
		t.Fatalf("parseDnsmasqLine leading dot = (%q, %v), want (example.com, true)", got, ok)
	}
}
