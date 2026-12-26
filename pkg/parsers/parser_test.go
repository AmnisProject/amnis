// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package parsers

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

const (
	testPrivKey = "dGVzdC1wcml2YXRlLWtleS1hd2czMS0wMDAwMDAwMDA="
	testPubKey  = "dGVzdC1wdWJsaWMta2V5LWF3ZzMxLTAwMDAwMDAwMDA="
	testHPK     = "dGVzdC1ocGsta2V5LWF3ZzMxLW1vZGVhLTAwMDAwMDA="
	testPSK     = "dGVzdC1wc2sta2V5LWF3ZzMxLW1vZGVhLTAwMDAwMDA="
)

func TestParse_RejectsLegacyAWG(t *testing.T) {
	t.Parallel()
	legacyFiles := []string{
		"awg_v1.5.conf",
		"awg_v1.5.vpn",
		"awg_v2.0.conf",
		"awg_v2.0.vpn",
	}

	for _, file := range legacyFiles {
		t.Run(file, func(t *testing.T) {
			t.Parallel()
			input := strings.TrimSpace(getTestFile(t, file))
			_, err := Parse(input, nil)
			if !errors.Is(err, ErrLegacyAWGVersion) {
				t.Fatalf("expected ErrLegacyAWGVersion for legacy fixture %s, got: %v", file, err)
			}
		})
	}
}

func TestParse_AWG31ModeA_ConfFixture(t *testing.T) {
	t.Parallel()

	input := getTestFile(t, "awg_v3.1.conf")
	cfg, err := Parse(input, nil)
	if err != nil {
		t.Fatalf("Parse AWG 3.1 Mode A fixture failed: %v", err)
	}
	if cfg.Protocol != ProtoAWG {
		t.Errorf("Protocol = %q, want %q", cfg.Protocol, ProtoAWG)
	}
	if cfg.Obfs["HeaderProtectionKey"] != testHPK {
		t.Errorf("unexpected HeaderProtectionKey: %v", cfg.Obfs["HeaderProtectionKey"])
	}
	if cfg.MTU != 1324 {
		t.Errorf("MTU = %d, want 1324", cfg.MTU)
	}
	if cfg.PersistentKeepalive != 25 {
		t.Errorf("PersistentKeepalive = %d, want 25", cfg.PersistentKeepalive)
	}
	pad, ok := cfg.Obfs["ContentPaddingAddition"].([]string)
	if !ok || len(pad) != 2 || pad[0] != "8" || pad[1] != "64" {
		t.Errorf("unexpected ContentPaddingAddition: %v", cfg.Obfs["ContentPaddingAddition"])
	}
}

func encodeAmneziaVPNLink(t *testing.T, payload any) string {
	t.Helper()
	rawJSON, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	var zbuf bytes.Buffer
	zw := zlib.NewWriter(&zbuf)
	if _, err := zw.Write(rawJSON); err != nil {
		t.Fatalf("zlib write: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zlib close: %v", err)
	}
	var framed bytes.Buffer
	_ = binary.Write(&framed, binary.BigEndian, uint32(len(rawJSON)))
	framed.Write(zbuf.Bytes())
	return "vpn://" + base64.RawURLEncoding.EncodeToString(framed.Bytes())
}

func TestParse_AWG31ModeA_VPNLink(t *testing.T) {
	t.Parallel()

	ini := getTestFile(t, "awg_v3.1.conf")
	lastCfg, _ := json.Marshal(map[string]any{
		"client_priv_key": testPrivKey,
		"server_pub_key":  testPubKey,
		"psk_key":         testPSK,
		"mtu":             1324,
		"config":          ini,
	})
	link := encodeAmneziaVPNLink(t, map[string]any{
		"description": "Edge AWG 3.1",
		"hostName":    "203.0.113.31",
		"containers": []any{
			map[string]any{
				"container": "amnezia-awg3",
				"awg": map[string]any{
					"port":        42791,
					"last_config": string(lastCfg),
				},
			},
		},
	})

	cfg, err := Parse(link, nil)
	if err != nil {
		t.Fatalf("Parse valid AWG 3.1 vpn:// failed: %v", err)
	}
	if cfg.Name != "Edge AWG 3.1" || cfg.Endpoint != "203.0.113.31:42791" || cfg.MTU != 1324 {
		t.Errorf("unexpected parsed vpn:// config: %+v", cfg)
	}
}

func TestParse_AWG31ModeA_VPNLink_DNSPlaceholders(t *testing.T) {
	t.Parallel()

	ini := strings.Replace(getTestFile(t, "awg_v3.1.conf"), "DNS = 1.1.1.1", "DNS = $PRIMARY_DNS, $SECONDARY_DNS", 1)
	if !strings.Contains(ini, "$PRIMARY_DNS") {
		t.Fatal("fixture awg_v3.1.conf did not contain expected DNS line")
	}
	lastCfg, _ := json.Marshal(map[string]any{
		"client_priv_key": testPrivKey,
		"server_pub_key":  testPubKey,
		"psk_key":         testPSK,
		"config":          ini,
	})
	link := encodeAmneziaVPNLink(t, map[string]any{
		"description": "Official Amnezia App Export",
		"hostName":    "203.0.113.31",
		"dns1":        "1.1.1.1",
		"dns2":        "1.0.0.1",
		"containers": []any{
			map[string]any{
				"container": "amnezia-awg3",
				"awg": map[string]any{
					"port":        42791,
					"last_config": string(lastCfg),
				},
			},
		},
	})

	cfg, err := Parse(link, nil)
	if err != nil {
		t.Fatalf("Parse vpn:// with $PRIMARY_DNS/$SECONDARY_DNS failed: %v", err)
	}
	if len(cfg.DNS) != 2 || cfg.DNS[0] != "1.1.1.1" || cfg.DNS[1] != "1.0.0.1" {
		t.Errorf("expected resolved DNS [1.1.1.1 1.0.0.1], got %v", cfg.DNS)
	}
}

func TestParse_StrictValidationRejections(t *testing.T) {
	t.Parallel()

	base := func(override string) string {
		return "[Interface]\nPrivateKey = " + testPrivKey + "\nHeaderProtectionKey = " + testHPK + "\n" +
			override + "\n[Peer]\nPublicKey = " + testPubKey + "\nEndpoint = 203.0.113.10:51820\n"
	}

	tests := []struct {
		name  string
		input string
	}{
		{"Missing PublicKey", "[Interface]\nPrivateKey = " + testPrivKey + "\nHeaderProtectionKey = " + testHPK + "\n[Peer]\nEndpoint = 203.0.113.10:51820\n"},
		{"Short PrivateKey", "[Interface]\nPrivateKey = dGVzdA==\nHeaderProtectionKey = " + testHPK + "\n[Peer]\nPublicKey = " + testPubKey + "\nEndpoint = 203.0.113.10:51820\n"},
		{"Malformed Endpoint", "[Interface]\nPrivateKey = " + testPrivKey + "\nHeaderProtectionKey = " + testHPK + "\n[Peer]\nPublicKey = " + testPubKey + "\nEndpoint = 203.0.113.10\n"},
		{"Endpoint Port Out Of Range", "[Interface]\nPrivateKey = " + testPrivKey + "\nHeaderProtectionKey = " + testHPK + "\n[Peer]\nPublicKey = " + testPubKey + "\nEndpoint = 203.0.113.10:99999\n"},
		{"Jmin Greater Than Jmax", base("Jc = 4\nJmin = 80\nJmax = 40")},
		{"S1 S2 Collision", base("S1 = 44\nS2 = 100")},
		{"Overlapping H1 H2", base("H1 = 100-200\nH2 = 150-300")},
		{"Three-Part Range", base("H1 = 10-20-30")},
		{"Invalid Bool Flag", base("RandomTrailers = maybe")},
		{"Multiple Peers", base("") + "\n[Peer]\nPublicKey = " + testPubKey + "\nEndpoint = 203.0.113.11:51820\n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if _, err := Parse(tt.input, nil); err == nil {
				t.Errorf("expected error for %s, got nil", tt.name)
			}
		})
	}
}

func TestParseAmneziaVPN_MalformedContainerNoPanic(t *testing.T) {
	t.Parallel()

	link := encodeAmneziaVPNLink(t, map[string]any{
		"containers": []any{nil},
	})
	if _, err := Parse(link, nil); err == nil {
		t.Fatal("expected error for null container element")
	}
}

func TestDecompressZlib_BlocksDecompressionBomb(t *testing.T) {
	t.Parallel()

	// Compress > 1 MB of zeros into a tiny zlib payload.
	var zbuf bytes.Buffer
	zw := zlib.NewWriter(&zbuf)
	_, _ = zw.Write(bytes.Repeat([]byte("A"), MaxConfigSize+64*1024))
	_ = zw.Close()

	_, err := DecompressZlib(zbuf.Bytes())
	if !errors.Is(err, ErrDecompressedTooLarge) {
		t.Fatalf("expected ErrDecompressedTooLarge, got %v", err)
	}
}

func TestParse_AWG31ModeA_CascadeRelay(t *testing.T) {
	t.Parallel()

	ini := strings.Join([]string{
		"[Interface]",
		"Address = 10.8.1.2/32",
		"PrivateKey = " + testPrivKey,
		"HeaderProtectionKey = " + testHPK,
		"ContentPaddingAddition = 0-32",
		"RandomTrailers = on",
		"DisableCookies = on",
		"[Peer]",
		"PublicKey = " + testPubKey,
		"AllowedIPs = 0.0.0.0/0",
		"Endpoint = 198.51.100.42:42791",
	}, "\n")
	lastCfg, err := json.Marshal(map[string]any{"config": ini})
	if err != nil {
		t.Fatalf("marshal last_config: %v", err)
	}

	link := encodeAmneziaVPNLink(t, map[string]any{
		"description": "Cascade Edge",
		"hostName":    "198.51.100.42",
		"containers": []any{
			map[string]any{
				"container": "amnezia-awg3",
				"awg": map[string]any{
					"port":             42791,
					"cascade_endpoint": "203.0.113.50",
					"cascade_port":     62000,
					"last_config":      string(lastCfg),
				},
			},
		},
	})

	cfg, err := Parse(link, nil)
	if err != nil {
		t.Fatalf("Parse vpn:// with cascade relay failed: %v", err)
	}
	if cfg.Endpoint != "198.51.100.42:42791" {
		t.Errorf("origin Endpoint = %q, want 198.51.100.42:42791", cfg.Endpoint)
	}
	if cfg.RelayHost != "203.0.113.50" || cfg.RelayPort != 62000 {
		t.Errorf("Relay = %s:%d, want 203.0.113.50:62000", cfg.RelayHost, cfg.RelayPort)
	}

	badLink := encodeAmneziaVPNLink(t, map[string]any{
		"description": "Bad Cascade",
		"hostName":    "198.51.100.42",
		"containers": []any{
			map[string]any{
				"container": "amnezia-awg3",
				"awg": map[string]any{
					"port":             42791,
					"cascade_endpoint": "203.0.113.50",
					"cascade_port":     99999,
					"last_config":      string(lastCfg),
				},
			},
		},
	})
	if _, err := Parse(badLink, nil); err == nil {
		t.Fatal("expected error for out-of-range cascade_port")
	}
}

func TestParse_AWG31_PersistentKeepaliveRange(t *testing.T) {
	t.Parallel()

	makeINI := func(keepalive string) string {
		return strings.Join([]string{
			"[Interface]",
			"Address = 10.8.1.14/32",
			"DNS = 1.1.1.1, 1.0.0.1",
			"PrivateKey = " + testPrivKey,
			"Jc = 5",
			"Jmin = 10",
			"Jmax = 50",
			"S1 = 12",
			"S2 = 12",
			"S3 = 12",
			"S4 = 12",
			"H1 = 1",
			"H2 = 2",
			"H3 = 3",
			"H4 = 4",
			"HeaderProtectionKey = " + testHPK,
			"RekeyAfterTime = 100-120",
			"RekeyTimeout = 3-7",
			"RejectAfterTime = 150-180",
			"KeepaliveTimeout = 5-15",
			"MaxHandshakeAttempts = 15-20",
			"RandomTrailers = on",
			"DisableCookies = on",
			"[Peer]",
			"PublicKey = " + testPubKey,
			"AllowedIPs = 0.0.0.0/0, ::/0",
			"Endpoint = 198.51.100.99:32843",
			"PersistentKeepalive = " + keepalive,
		}, "\n")
	}

	cfg, err := Parse(makeINI("25-35"), nil)
	if err != nil {
		t.Fatalf("Parse range keepalive failed: %v", err)
	}
	if cfg.PersistentKeepalive != 25 || cfg.PersistentKeepaliveMax != 35 || cfg.KeepaliveString() != "25-35" {
		t.Fatalf("got keepalive %d-%d (%q), want 25-35", cfg.PersistentKeepalive, cfg.PersistentKeepaliveMax, cfg.KeepaliveString())
	}

	cfgComment, err := Parse(makeINI("25-35 # randomized"), nil)
	if err != nil || cfgComment.KeepaliveString() != "25-35" {
		t.Fatalf("Parse keepalive with inline comment failed: cfg=%+v err=%v", cfgComment, err)
	}

	cfgEq, err := Parse(makeINI("25-25"), nil)
	if err != nil || cfgEq.PersistentKeepalive != 25 || cfgEq.PersistentKeepaliveMax != 0 || cfgEq.KeepaliveString() != "25" {
		t.Fatalf("equal range should collapse: got %d-%d (%q) err=%v", cfgEq.PersistentKeepalive, cfgEq.PersistentKeepaliveMax, cfgEq.KeepaliveString(), err)
	}

	for _, bad := range []string{"35-25", "25-70000", "abc-35", "25-"} {
		if _, err := Parse(makeINI(bad), nil); err == nil {
			t.Errorf("expected error for invalid PersistentKeepalive %q", bad)
		}
	}
}
