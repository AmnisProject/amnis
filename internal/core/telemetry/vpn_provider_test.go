// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package telemetry

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestVPNProvider_Provide_ActiveTunnel(t *testing.T) {
	t.Parallel()
	probe := func(_ context.Context) (VPNTunnelState, bool) {
		return VPNTunnelState{
			Active:       true,
			Protocol:     "AmneziaWG",
			Endpoint:     "203.0.113.10",
			Iface:        "nwg0",
			HandshakeAge: 30 * time.Second,
		}, true
	}

	p := NewVPNProvider(probe)
	p.localProbe = func() (VPNTunnelState, bool) { return VPNTunnelState{}, false }
	snap := &Snapshot{}
	p.Provide(context.Background(), snap)

	if !snap.Network.VPNActive || snap.Network.VPNProtocol != "AmneziaWG" || snap.Network.VPNEndpoint != "203.0.113.10" {
		t.Fatalf("unexpected network snapshot: %+v", snap.Network)
	}
	if snap.Network.VPNHandshakeAge != 30*time.Second {
		t.Errorf("VPNHandshakeAge = %s, want 30s", snap.Network.VPNHandshakeAge)
	}
}

func TestVPNProvider_Provide_NilProbeRunsLocalProbe(t *testing.T) {
	t.Parallel()
	p := NewVPNProvider(nil)
	p.localProbe = func() (VPNTunnelState, bool) {
		return VPNTunnelState{Active: true, Protocol: "AmneziaWG", Endpoint: "awg0", Iface: "awg0"}, true
	}

	snap := &Snapshot{}
	p.Provide(context.Background(), snap)
	if !snap.Network.VPNActive || snap.Network.VPNEndpoint != "awg0" {
		t.Fatalf("expected userspace awg0 detected even when probe is nil, got %+v", snap.Network)
	}
}

func TestVPNProvider_Provide_ProbeError_RetainsPrevious(t *testing.T) {
	t.Parallel()
	var fail atomic.Bool
	probe := func(_ context.Context) (VPNTunnelState, bool) {
		if fail.Load() {
			return VPNTunnelState{}, false
		}
		return VPNTunnelState{Active: true, Protocol: "AmneziaWG", Endpoint: "203.0.113.10"}, true
	}

	p := NewVPNProvider(probe)
	p.localProbe = func() (VPNTunnelState, bool) { return VPNTunnelState{}, false }
	p.ttl = 1 * time.Hour

	snap := &Snapshot{}
	p.Provide(context.Background(), snap)
	if !snap.Network.VPNActive {
		t.Fatal("initial provide must populate VPNActive")
	}

	fail.Store(true)
	p.mu.Lock()
	p.lastUpdate = time.Now().Add(-2 * time.Hour)
	p.mu.Unlock()
	p.Provide(context.Background(), snap)

	if !snap.Network.VPNActive {
		t.Error("expected previous VPNActive=true retained on transient probe error")
	}
}

func TestNormalizeHandshakeAge_RelativeSecondsAndUnixEpoch(t *testing.T) {
	t.Parallel()
	if got := NormalizeHandshakeAge(0); got != 0 {
		t.Errorf("NormalizeHandshakeAge(0) = %v, want 0", got)
	}
	if got := NormalizeHandshakeAge(-5); got != 0 {
		t.Errorf("NormalizeHandshakeAge(-5) = %v, want 0", got)
	}
	// KeeneticOS 5.2 RCI reports relative seconds (e.g. 79).
	if got := NormalizeHandshakeAge(79); got != 79*time.Second {
		t.Errorf("NormalizeHandshakeAge(79) = %v, want 79s", got)
	}
	// Unix epoch timestamp.
	ts := int(time.Now().Add(-45 * time.Second).Unix())
	got := NormalizeHandshakeAge(ts)
	if got < 43*time.Second || got > 47*time.Second {
		t.Errorf("NormalizeHandshakeAge(unix -45s) = %v, want ~45s", got)
	}
}
