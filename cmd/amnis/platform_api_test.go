// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"encoding/json"
	"testing"

	"github.com/AmnisProject/amnis/internal/platform/api"
	"github.com/AmnisProject/amnis/internal/platform/rci"
	"github.com/AmnisProject/amnis/internal/platform/rci/flex"
)

func TestMergeRunningTunnelConfig_EnrichesSystemTunnel(t *testing.T) {
	t.Parallel()

	info := api.SystemTunnelInfo{
		Name:     "Wireguard0",
		Endpoint: "SYSTEM",
		Iface:    "nwg0",
	}
	rc := &rci.RunningInterfaceConfig{
		Description: "Legacy Home WG",
		IP: &rci.RunningInterfaceIPConf{
			MTU:     flex.String("1340"),
			Address: json.RawMessage(`{"address":"10.8.1.2","mask":"255.255.255.255"}`),
		},
		Wireguard: &rci.WGConfig{
			Peer: []rci.WGPeerConfig{{
				Key:               "dGVzdC1wdWJsaWMta2V5LTAwMDAwMDAwMDAwMDAwMDA=",
				Endpoint:          &rci.WGEndpoint{Address: "198.51.100.10:443"},
				KeepaliveInterval: &rci.WGKeepalive{Interval: 25},
			}},
			ASC: &rci.WGObfuscation{
				Jc:                  new(4),
				Jmin:                new(40),
				Jmax:                new(70),
				S1:                  new(15),
				H1:                  flex.String("10001-10099"),
				I1:                  flex.String("<b 0xdeadbeef>"),
				I2:                  flex.String("<r 32>"),
				HeaderProtectionKey: "dGVzdC1zZWNyZXQtaHAtay0wMDAwMDAwMDAwMDAwMDA=",
				DisableCookies:      new(1),
			},
		},
	}

	mergeRunningTunnelConfig(&info, rc)

	if info.Description != "Legacy Home WG" {
		t.Errorf("Description = %q, want Legacy Home WG", info.Description)
	}
	if info.Endpoint != "198.51.100.10:443" {
		t.Errorf("Endpoint = %q, want 198.51.100.10:443", info.Endpoint)
	}
	if info.Address != "10.8.1.2" || info.MTU != 1340 || info.Keepalive != 25 {
		t.Errorf("unexpected ip/keepalive: addr=%q mtu=%d ka=%d", info.Address, info.MTU, info.Keepalive)
	}
	if !info.HeaderProtection || !info.DisableCookies || info.CPSCount != 2 {
		t.Errorf("unexpected asc flags: hp=%v dc=%v cps=%d", info.HeaderProtection, info.DisableCookies, info.CPSCount)
	}
	if info.ObfsParams["Jc"] != "4" || info.ObfsParams["H1"] != "10001-10099" {
		t.Errorf("unexpected obfs params: %+v", info.ObfsParams)
	}
	if _, leaked := info.ObfsParams["HeaderProtectionKey"]; leaked {
		t.Fatal("HeaderProtectionKey secret leaked into ObfsParams")
	}
}
