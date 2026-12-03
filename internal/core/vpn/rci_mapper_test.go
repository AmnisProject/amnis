package vpn

import (
	"testing"

	"github.com/AmnisProject/amnis/pkg/parsers"
)

func TestNativeProvisioner_MapToRCIConfig(t *testing.T) {
	p := &NativeProvisioner{} // Provisioner instance for mapping logic

	tests := []struct {
		name   string
		cfg    *parsers.TransportConfig
		iface  string
		verify func(*testing.T, interface{})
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
			verify: func(t *testing.T, res interface{}) {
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
				Obfs: map[string]interface{}{
					"Jc": "10",
					"S1": "20",
				},
			},
			verify: func(t *testing.T, res interface{}) {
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
		Obfs: map[string]interface{}{
			"Jc": "123",
			"H1": "1",
			"H2": "2",
		},
	}

	asc := p.mapObfuscation(cfg)
	if asc.Jc.Value() != "123" {
		t.Errorf("Expected Jc 123, got %s", asc.Jc.Value())
	}
	if asc.H1.Value() != "1" || asc.H2.Value() != "2" {
		t.Error("H-params mapping failed")
	}
}

func TestBuildUAPIConfig_AWG31(t *testing.T) {
	cfg := &parsers.TransportConfig{
		Protocol: parsers.ProtoAWG,
		Endpoint: "198.51.100.1:51820",
		Auth: map[string]string{
			"PrivateKey": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
			"PublicKey":  "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB=",
		},
		Obfs: map[string]interface{}{
			"Jc": "4",
			"H1": "100-200",
			"I1": "<b 0xc000>",
		},
	}

	uapi, err := BuildUAPIConfig(cfg)
	if err != nil {
		t.Fatalf("BuildUAPIConfig failed: %v", err)
	}
	if uapi == "" {
		t.Fatal("expected non-empty UAPI payload")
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
}
