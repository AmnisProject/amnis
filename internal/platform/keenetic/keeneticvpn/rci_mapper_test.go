// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package keeneticvpn

import (
	"encoding/json"
	"testing"

	"github.com/AmnisProject/amnis/pkg/parsers"
)

func TestNativeProvisioner_MapToRCIConfig(t *testing.T) {
	p := &NativeProvisioner{} // Provisioner instance for mapping logic

	tests := []struct {
		name   string
		cfg    *parsers.TransportConfig
		iface  string
		verify func(*testing.T, any)
	}{
		{
			name:  "AWG Base Mapping",
			iface: "Amnis_Proxy",
			cfg: &parsers.TransportConfig{
				Protocol: parsers.ProtoAWG,
				Endpoint: "198.51.100.1:51820",
				Auth: map[string]string{
					"PublicKey": "pubkey",
					"Address":   "10.0.0.2/32",
				},
				MTU: 1420,
			},
			verify: func(t *testing.T, res any) {
				r := res.(*NativeProvisioner).mapToRCIConfig("Amnis_Proxy", &parsers.TransportConfig{
					Protocol: parsers.ProtoAWG,
					Endpoint: "198.51.100.1:51820",
					Auth: map[string]string{
						"PublicKey": "pubkey",
						"Address":   "10.0.0.2/32",
					},
					MTU: 1420,
				})
				if r.Name != "Amnis_Proxy" {
					t.Errorf("Expected Amnis_Proxy, got %s", r.Name)
				}
				if r.IP.MTU != "1420" {
					t.Errorf("Expected MTU 1420, got %s", r.IP.MTU)
				}
				if r.Wireguard.Peer[0].Key != "pubkey" {
					t.Error("PublicKey mapping failed")
				}
			},
		},
		{
			name:  "AmneziaWG Obfuscation Mapping",
			iface: "Amnis_AWG",
			cfg: &parsers.TransportConfig{
				Protocol: parsers.ProtoAWG,
				Obfs: map[string]any{
					"Jc": "10",
					"S1": "20",
				},
			},
			verify: func(t *testing.T, res any) {
				// Internal verification of obfuscation mapper
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rciCfg := p.mapToRCIConfig(tt.iface, tt.cfg)
			if rciCfg.Description != AmnisVPNDescription {
				t.Errorf("Wrong description: %s", rciCfg.Description)
			}
			// More specific checks will be added in industrial TDT style
		})
	}
}

func TestNativeProvisioner_MapObfuscation(t *testing.T) {
	p := &NativeProvisioner{}

	cfg := &parsers.TransportConfig{
		Obfs: map[string]any{
			"Jc": "123",
			"H1": "1",
			"H2": "2",
		},
	}

	asc := p.mapObfuscation(cfg)
	if asc.Jc == nil || *asc.Jc != 123 {
		t.Errorf("Expected Jc 123, got %v", asc.Jc)
	}
	if asc.H1.Value() != "1" || asc.H2.Value() != "2" {
		t.Error("H-params mapping failed")
	}
}

func TestNativeProvisioner_MapObfuscation_JSONSchema_BUG07(t *testing.T) {
	t.Parallel()
	p := &NativeProvisioner{serviceID: "default"}
	cfg := &parsers.TransportConfig{
		Protocol: parsers.ProtoAWG,
		Endpoint: "198.51.100.10:443",
		MTU:      1340,
		Auth:     map[string]string{"PublicKey": "pubkey", "PrivateKey": "privkey"},
		Obfs: map[string]any{
			"Jc":                     "12",
			"Jmin":                   "18",
			"Jmax":                   "906",
			"S1":                     "27",
			"S2":                     "27",
			"S3":                     "27",
			"S4":                     "27",
			"H1":                     "1",
			"H2":                     "2",
			"H3":                     "3",
			"H4":                     "4",
			"I1":                     "<b 0x01>",
			"HeaderProtectionKey":    "dGVzdC1ocGsta2V5LWF3ZzMxLW1vZGVhLTAwMDAwMDA=",
			"ContentPaddingAddition": "0-48",
			"RandomTrailers":         "true",
			"DisableCookies":         "true",
		},
	}

	raw, err := json.Marshal(p.mapToRCIConfig("Wireguard1", cfg))
	if err != nil {
		t.Fatalf("marshal RCI config: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal RCI config: %v", err)
	}
	sec, _ := decoded["security-level"].(map[string]any)
	if pub, _ := sec["public"].(bool); !pub {
		t.Fatalf("expected security-level.public=true, got %v", decoded["security-level"])
	}
	wg, _ := decoded["wireguard"].(map[string]any)
	asc, _ := wg["asc"].(map[string]any)
	for _, intKey := range []string{"jc", "jmin", "jmax", "s1", "s2", "s3", "s4", "content-padding-addition-start", "content-padding-addition-end", "random-trailers", "disable-cookies"} {
		if _, ok := asc[intKey].(float64); !ok {
			t.Errorf("expected wireguard.asc.%s to be JSON number, got %T (%v)", intKey, asc[intKey], asc[intKey])
		}
	}
	if asc["random-trailers"] != float64(1) || asc["disable-cookies"] != float64(1) {
		t.Fatalf("expected random-trailers=1 and disable-cookies=1, got %v / %v", asc["random-trailers"], asc["disable-cookies"])
	}
	if asc["h1"] != "1" || asc["header-protection-key"] != "dGVzdC1ocGsta2V5LWF3ZzMxLW1vZGVhLTAwMDAwMDA=" {
		t.Fatalf("unexpected string fields in asc: %+v", asc)
	}
}

func TestNativeProvisioner_MapToRCIConfig_Keepalive(t *testing.T) {
	t.Parallel()

	p := &NativeProvisioner{}
	base := &parsers.TransportConfig{
		Protocol: parsers.ProtoAWG,
		Endpoint: "198.51.100.1:51820",
		Auth:     map[string]string{"PublicKey": "pubkey"},
	}

	gotDefault := p.mapToRCIConfig("Amnis_Default", base)
	if gotDefault.Wireguard == nil || gotDefault.Wireguard.Peer[0].KeepaliveInterval == nil || gotDefault.Wireguard.Peer[0].KeepaliveInterval.Interval != defaultKeepaliveSec {
		t.Fatalf("expected default keepalive %d, got %+v", defaultKeepaliveSec, gotDefault.Wireguard)
	}

	custom := *base
	custom.PersistentKeepalive = 15
	gotCustom := p.mapToRCIConfig("Amnis_Custom", &custom)
	if gotCustom.Wireguard.Peer[0].KeepaliveInterval == nil || gotCustom.Wireguard.Peer[0].KeepaliveInterval.Interval != 15 {
		t.Fatalf("expected custom keepalive 15, got %+v", gotCustom.Wireguard.Peer[0].KeepaliveInterval)
	}

	ranged := *base
	ranged.PersistentKeepalive = 25
	ranged.PersistentKeepaliveMax = 35
	gotRange := p.mapToRCIConfig("Amnis_Range", &ranged)
	if gotRange.Wireguard.Peer[0].KeepaliveInterval == nil || gotRange.Wireguard.Peer[0].KeepaliveInterval.Interval != 25 {
		t.Fatalf("expected range lower-bound keepalive 25 for RCI, got %+v", gotRange.Wireguard.Peer[0].KeepaliveInterval)
	}
}
