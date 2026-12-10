// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package dns

import (
	"testing"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

type stubDevResolver map[string]struct {
	mode    string
	name    string
	routeID uint32
}

func (s stubDevResolver) ResolveClientIP(ip string) (mode, name string, routeID uint32, ok bool) {
	v, ok := s[ip]
	return v.mode, v.name, v.routeID, ok
}

func TestResolveClientDecision_PerDeviceModes(t *testing.T) {
	t.Parallel()

	b := NewAmnisDNSBridge(nil, nil, logger.NewDiscard())
	b.SetDeviceResolver(stubDevResolver{
		"192.168.1.10": {mode: config.DeviceModeDirect, name: "Work-Laptop", routeID: 1},
		"192.168.1.20": {mode: config.DeviceModeFullVPN, name: "AppleTV", routeID: 2},
		"192.168.1.30": {mode: config.DeviceModeSplit, name: "Phone", routeID: 1},
	})

	cases := []struct {
		name       string
		clientIP   string
		matched    bool
		bypass     bool
		wantStatus string
		wantInject bool
		wantDevice string
	}{
		{name: "direct client skips ipset even on ULM match", clientIP: "192.168.1.10", matched: true, wantStatus: "DIRECT_DEV", wantInject: false, wantDevice: "Work-Laptop"},
		{name: "full vpn client skips ipset", clientIP: "192.168.1.20", matched: true, wantStatus: "FULL_VPN", wantInject: false, wantDevice: "AppleTV"},
		{name: "split client bypass list reports BYPASS", clientIP: "192.168.1.30", bypass: true, wantStatus: "BYPASS", wantInject: false, wantDevice: "Phone"},
		{name: "split client injects on match", clientIP: "192.168.1.30", matched: true, wantStatus: "HIT", wantInject: true, wantDevice: "Phone"},
		{name: "split client passes on miss", clientIP: "192.168.1.30", matched: false, wantStatus: "PASS", wantInject: false, wantDevice: "Phone"},
		{name: "unknown client injects on match", clientIP: "192.168.1.99", matched: true, wantStatus: "HIT", wantInject: true, wantDevice: ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			status, inject, dev := b.resolveClientDecision(tc.clientIP, queryInspection{isMatch: tc.matched, isBypass: tc.bypass})
			if status != tc.wantStatus || inject != tc.wantInject || dev != tc.wantDevice {
				t.Fatalf("got (%q, %v, %q), want (%q, %v, %q)",
					status, inject, dev, tc.wantStatus, tc.wantInject, tc.wantDevice)
			}
		})
	}
}
