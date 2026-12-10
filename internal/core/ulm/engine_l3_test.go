// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package ulm

import (
	"net"
	"testing"
)

func TestL3Engine_Storage_Industrial(t *testing.T) {
	engine := NewL3Engine()

	t.Run("Add and Count Public CIDR", func(t *testing.T) {
		if err := engine.Add("198.51.100.0/24", 1); err != nil {
			t.Fatalf("unexpected error for public CIDR: %v", err)
		}
		if err := engine.Add("203.0.113.0/24", 2); err != nil {
			t.Fatalf("unexpected error for public CIDR: %v", err)
		}

		if engine.Count() != 2 {
			t.Errorf("expected 2 entries, got %d", engine.Count())
		}

		entries := engine.Entries()
		if len(entries) != 2 {
			t.Errorf("expected 2 entries in list, got %d", len(entries))
		}
	})

	t.Run("Rejects Private Reserved and Broad CIDRs", func(t *testing.T) {
		for _, bad := range []string{"invalid-ip", "10.0.0.0/8", "192.168.1.0/24", "127.0.0.0/8", "0.0.0.0/1", "100.64.0.0/10"} {
			if err := engine.Add(bad, 1); err == nil {
				t.Errorf("expected error for %q, got nil", bad)
			}
		}
	})

	t.Run("Bypass Precedence and Longest Prefix Match", func(t *testing.T) {
		e := NewL3Engine()
		_ = e.Add("198.51.100.0/24", 1)
		_ = e.Add("198.51.100.128/25", RouteBypass)
		route, _, ok := e.MatchIP(net.ParseIP("198.51.100.130"))
		if !ok || route != RouteBypass {
			t.Fatalf("expected longest-prefix bypass, got route=%d ok=%v", route, ok)
		}
		_ = e.Add("203.0.113.0/24", 1)
		_ = e.Add("203.0.113.0/24", RouteBypass)
		route2, _, ok2 := e.MatchIP(net.ParseIP("203.0.113.5"))
		if !ok2 || route2 != RouteBypass {
			t.Fatalf("expected bypass override on duplicate CIDR, got route=%d ok=%v", route2, ok2)
		}
	})

	t.Run("Clear Engine", func(t *testing.T) {
		engine.Clear()
		if engine.Count() != 0 {
			t.Error("expected 0 entries after Clear()")
		}
	})
}
