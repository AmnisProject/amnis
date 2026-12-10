// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package config

import (
	"encoding/json"
	"testing"
)

func TestWebUIConfigValidationAndDefaults(t *testing.T) {
	t.Parallel()

	var zero WebUIConfig
	if zero.EffectivePort() != DefaultWebUIPort {
		t.Fatalf("got port %d, want %d", zero.EffectivePort(), DefaultWebUIPort)
	}
	if zero.EffectiveSessionTTLHours() != DefaultWebUISessionTTLHours {
		t.Fatalf("got ttl %d, want %d", zero.EffectiveSessionTTLHours(), DefaultWebUISessionTTLHours)
	}

	cases := []struct {
		name    string
		cfg     WebUIConfig
		wantErr bool
	}{
		{name: "disabled zero", cfg: WebUIConfig{}, wantErr: false},
		{name: "valid custom", cfg: WebUIConfig{Enabled: true, Port: 8443, SessionTTLHours: 24}, wantErr: false},
		{name: "privileged port rejected", cfg: WebUIConfig{Enabled: true, Port: 80}, wantErr: true},
		{name: "port out of range", cfg: WebUIConfig{Enabled: true, Port: 70000}, wantErr: true},
		{name: "negative ttl", cfg: WebUIConfig{SessionTTLHours: -1}, wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.cfg.Validate()
			if (err != nil) != tc.wantErr {
				t.Fatalf("Validate() err=%v, wantErr=%v", err, tc.wantErr)
			}
		})
	}
}

func TestDevicePoliciesValidationAndClone(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		devices []DevicePolicy
		wantErr bool
	}{
		{
			name: "valid mixed modes",
			devices: []DevicePolicy{
				{MAC: "AA:BB:CC:DD:EE:FF", Name: "AppleTV", Mode: DeviceModeFullVPN, RouteID: 2},
				{MAC: "11-22-33-44-55-66", Name: "Laptop", Mode: DeviceModeDirect},
				{MAC: "00:11:22:33:44:55", Mode: DeviceModeSplit},
			},
			wantErr: false,
		},
		{
			name:    "invalid mac",
			devices: []DevicePolicy{{MAC: "not-a-mac", Mode: DeviceModeDirect}},
			wantErr: true,
		},
		{
			name:    "invalid mode",
			devices: []DevicePolicy{{MAC: "aa:bb:cc:dd:ee:ff", Mode: "turbo"}},
			wantErr: true,
		},
		{
			name:    "route id exceeds max",
			devices: []DevicePolicy{{MAC: "aa:bb:cc:dd:ee:ff", Mode: DeviceModeFullVPN, RouteID: MaxRouteID + 1}},
			wantErr: true,
		},
		{
			name: "duplicate mac case-insensitive",
			devices: []DevicePolicy{
				{MAC: "aa:bb:cc:dd:ee:ff", Mode: DeviceModeDirect},
				{MAC: "AA-BB-CC-DD-EE-FF", Mode: DeviceModeFullVPN, RouteID: 1},
			},
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := ValidateDevicePolicies(tc.devices)
			if (err != nil) != tc.wantErr {
				t.Fatalf("ValidateDevicePolicies() err=%v, wantErr=%v", err, tc.wantErr)
			}
		})
	}

	cfg := Default()
	cfg.WebUI = WebUIConfig{Enabled: true, Port: 9780}
	cfg.Devices = []DevicePolicy{{MAC: "aa:bb:cc:dd:ee:ff", Name: "TV", Mode: DeviceModeFullVPN, RouteID: 3}}

	cloned := cfg.Clone()
	cloned.Devices[0].Name = "Mutated"
	if cfg.Devices[0].Name != "TV" {
		t.Fatal("Clone() did not deep-copy Devices slice")
	}

	policies := ActiveRoutePolicies(cfg)
	if len(policies) != 2 || policies[1].RouteID != 3 {
		t.Fatalf("ActiveRoutePolicies()=%+v, want RouteID 1 and 3", policies)
	}

	// Backward compatibility: legacy JSON without webui/devices unmarshals cleanly.
	legacyJSON := `{"version":1,"network":{"anchor_interface":"br0","disable_ipv6":true},"dns":{"mode":"standalone","listen_port":9753}}`
	legacy := Default()
	if err := json.Unmarshal([]byte(legacyJSON), legacy); err != nil {
		t.Fatalf("legacy unmarshal failed: %v", err)
	}
	if err := legacy.Validate(); err != nil {
		t.Fatalf("legacy validate failed: %v", err)
	}
	if legacy.WebUI.Enabled || len(legacy.Devices) != 0 {
		t.Fatalf("expected disabled webui and empty devices for legacy config")
	}
}
