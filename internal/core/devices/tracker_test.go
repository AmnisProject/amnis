// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package devices

import (
	"context"
	"testing"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

type stubHotspot struct {
	hosts []HotspotHost
	err   error
}

func (s *stubHotspot) ListHotspotHosts(context.Context) ([]HotspotHost, error) {
	return s.hosts, s.err
}

type stubApplier struct {
	rules   []KernelRule
	backend string
}

func (s *stubApplier) ApplyDeviceRules(_ context.Context, rules []KernelRule) (string, error) {
	s.rules = append([]KernelRule(nil), rules...)
	if s.backend == "" {
		return "xt_mac", nil
	}
	return s.backend, nil
}

func TestTracker_RefreshSyncAndResolveClientIP(t *testing.T) {
	t.Parallel()

	src := &stubHotspot{
		hosts: []HotspotHost{
			{MAC: "AA:BB:CC:DD:EE:01", IP: "192.168.1.10", Name: "AppleTV", Active: true},
			{MAC: "AA:BB:CC:DD:EE:02", IP: "192.168.1.11", Hostname: "work-mac", Active: true},
			{MAC: "AA:BB:CC:DD:EE:03", IP: "192.168.1.12", Name: "Phone", Active: true},
		},
	}
	applier := &stubApplier{backend: "xt_mac"}
	tracker := NewTracker(src, applier, logger.NewDiscard())

	policies := []config.DevicePolicy{
		{MAC: "aa:bb:cc:dd:ee:01", Mode: config.DeviceModeFullVPN, RouteID: 2},
		{MAC: "aa:bb:cc:dd:ee:02", Mode: config.DeviceModeDirect},
		{MAC: "aa:bb:cc:dd:ee:99", Name: "Offline-PS5", Mode: config.DeviceModeFullVPN, RouteID: 1},
	}

	if err := tracker.SyncKernel(context.Background(), policies); err != nil {
		t.Fatalf("SyncKernel() error = %v", err)
	}

	mode, name, routeID, ok := tracker.ResolveClientIP("192.168.1.10")
	if !ok || mode != config.DeviceModeFullVPN || name != "AppleTV" || routeID != 2 {
		t.Fatalf("ResolveClientIP(AppleTV) = (%q, %q, %d, %v)", mode, name, routeID, ok)
	}

	mode, name, _, ok = tracker.ResolveClientIP("192.168.1.11")
	if !ok || mode != config.DeviceModeDirect || name != "work-mac" {
		t.Fatalf("ResolveClientIP(work-mac) = (%q, %q, %v)", mode, name, ok)
	}

	mode, _, _, ok = tracker.ResolveClientIP("192.168.1.12")
	if !ok || mode != config.DeviceModeSplit {
		t.Fatalf("ResolveClientIP(Phone) = (%q, %v), want split", mode, ok)
	}

	snap := tracker.Snapshot()
	if snap.Backend != "xt_mac" || len(snap.Devices) != 4 {
		t.Fatalf("unexpected snapshot: backend=%q len=%d", snap.Backend, len(snap.Devices))
	}
	if len(applier.rules) != 3 {
		t.Fatalf("expected 3 non-split kernel rules, got %+v", applier.rules)
	}
	if applier.rules[0].Fwmark != config.ResolveRoutePolicy(2).Fwmark || applier.rules[0].IP != "192.168.1.10" {
		t.Fatalf("unexpected first kernel rule: %+v", applier.rules[0])
	}
}
