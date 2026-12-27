// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package diag

import (
	"errors"
	"net"
	"testing"

	"github.com/AmnisProject/amnis/internal/core/config"
)

func isolateIfaceProbes(t *testing.T) {
	t.Helper()
	oldRoute := pbrRouteReader
	oldIfaces := netIfacesFn
	oldByName := netIfaceByName
	oldResolver := getNativeTunnelResolver()
	t.Cleanup(func() {
		pbrRouteReader = oldRoute
		netIfacesFn = oldIfaces
		netIfaceByName = oldByName
		SetNativeTunnelResolver(oldResolver)
	})
	SetNativeTunnelResolver(nil)
	pbrRouteReader = func(int) (string, error) { return "", errors.New("no route") }
	netIfacesFn = func() ([]net.Interface, error) { return nil, nil }
	netIfaceByName = func(string) (*net.Interface, error) { return nil, errors.New("not found") }
}

func TestDetectTunnelIface_PrefersPBRTableOverForeignNWG0_BUG06(t *testing.T) {
	isolateIfaceProbes(t)
	netIfacesFn = func() ([]net.Interface, error) {
		return []net.Interface{{Name: "nwg0"}, {Name: "nwg1"}}, nil
	}
	pbrRouteReader = func(tableID int) (string, error) {
		if tableID == 100 {
			return "prohibit default metric 100\ndefault dev nwg1 scope link metric 1\n", nil
		}
		return "", nil
	}

	cfg := config.Default()
	cfg.Connections = []config.ActiveConnection{
		{ID: "default", Profile: "imported.conf", Backend: "native", RouteID: 1, Enabled: true},
	}

	if got := DetectTunnelIface(cfg); got != "nwg1" {
		t.Fatalf("expected nwg1 from PBR table 100 instead of foreign nwg0, got %q", got)
	}
}

func TestDetectTunnelIface_PrefersNativeOwnerResolverAndAvoidsForeignNWG0_BUG06(t *testing.T) {
	isolateIfaceProbes(t)
	netIfacesFn = func() ([]net.Interface, error) {
		return []net.Interface{{Name: "nwg0"}, {Name: "nwg1"}}, nil
	}
	SetNativeTunnelResolver(func(connID string) (string, bool) {
		if connID == "default" {
			return "nwg1", true
		}
		return "", true
	})

	cfg := config.Default()
	cfg.Connections = []config.ActiveConnection{
		{ID: "default", Profile: "imported.conf", Backend: "native", RouteID: 1, Enabled: true},
	}
	if got := DetectTunnelIface(cfg); got != "nwg1" {
		t.Fatalf("expected nwg1 from Amnis-Native-VPN RCI resolver, got %q", got)
	}

	// When RCI authoritatively reports no Amnis-owned interface, never fall back to foreign nwg0.
	cfg.Connections[0].ID = "other"
	if got := DetectTunnelIface(cfg); got != "" {
		t.Fatalf("expected empty iface when RCI confirms no Amnis native interface, got %q", got)
	}
}

func TestDetectTunnelIface_UserspaceIgnoresForeignNWG0_BUG06(t *testing.T) {
	isolateIfaceProbes(t)
	netIfacesFn = func() ([]net.Interface, error) {
		return []net.Interface{{Name: "nwg0"}}, nil
	}

	cfg := config.Default()
	cfg.Connections = []config.ActiveConnection{
		{ID: "default", Profile: "imported.conf", Backend: "userspace", RouteID: 1, Enabled: true},
	}
	if got := DetectTunnelIface(cfg); got != "awg0" {
		t.Fatalf("expected awg0 for userspace backend even when foreign nwg0 exists, got %q", got)
	}
}
