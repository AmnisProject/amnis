// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"context"
	"strings"
	"testing"

	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/testutil/netstacktest"
	"github.com/AmnisProject/amnis/pkg/parsers"
)

func TestUserspaceProvisioner_ConfigureTunnelDataPlane(t *testing.T) {
	t.Parallel()
	l := logger.NewDiscard()
	stack := netstacktest.NewMockManager()
	uv := NewUserspaceProvisioner("uapi-1", stack, l)

	cfg := &parsers.TransportConfig{
		Name:    "awg31",
		Address: []string{"10.8.1.2/32"},
		MTU:     1324,
	}

	if err := uv.configureTunnelDataPlane(context.Background(), cfg); err != nil {
		t.Fatalf("configureTunnelDataPlane failed: %v", err)
	}

	if got := stack.NetMock.ConfiguredIface["awg0"]; got != "10.8.1.2/32@1324" {
		t.Errorf("expected ConfiguredIface[awg0]=10.8.1.2/32@1324, got %s", got)
	}

	foundMasq := false
	for _, r := range stack.FirewallMock.AppliedRules {
		if r == "masq:awg0" {
			foundMasq = true
			break
		}
	}
	if !foundMasq {
		t.Errorf("expected masq:awg0 in FirewallMock.AppliedRules, got %v", stack.FirewallMock.AppliedRules)
	}

	if len(stack.PBRMock.Applied) != 1 || stack.PBRMock.Applied[0].Interface != "awg0" {
		t.Errorf("expected PBR applied to awg0, got %+v", stack.PBRMock.Applied)
	}
}

func TestBuildUAPIConfig_RangeFormatting(t *testing.T) {
	t.Parallel()
	cfg := &parsers.TransportConfig{
		Auth: map[string]string{
			"PrivateKey": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
			"PublicKey":  "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB=",
		},
		Obfs: map[string]interface{}{
			"Jc":                     "5",
			"H1":                     []string{"1081077383", "1505901623"},
			"I1":                     "<b 0xc700000001>",
			"HeaderProtectionKey":    "CCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCC=",
			"ContentPaddingAddition": []string{"0", "48"},
			"RandomTrailers":         "on",
			"DisableCookies":         "on",
		},
		Endpoint: "198.51.100.1:51820",
	}

	uapi, err := BuildUAPIConfig(cfg)
	if err != nil {
		t.Fatalf("BuildUAPIConfig failed: %v", err)
	}
	for _, want := range []string{
		"h1=1081077383-1505901623\n",
		"i1=<b 0xc700000001>\n",
		"header_protection_key=0820820820820820820820820820820820820820820820820820820820820820\n",
		"content_padding_addition=0-48\n",
		"random_trailers=true\n",
		"disable_cookies=true\n",
	} {
		if !strings.Contains(uapi, want) {
			t.Errorf("expected %q in UAPI output, got:\n%s", want, uapi)
		}
	}
}

func TestBuildUAPIConfig_AWG31(t *testing.T) {
	t.Parallel()
	cfg := &parsers.TransportConfig{
		Protocol: parsers.ProtoAWG,
		Endpoint: "198.51.100.1:51820",
		Auth: map[string]string{
			"PrivateKey": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
			"PublicKey":  "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB=",
		},
		Obfs: map[string]interface{}{
			"Jc":                  "4",
			"H1":                  "100-200",
			"I1":                  "<b 0xc000>",
			"HeaderProtectionKey": "CCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCC=",
		},
	}

	uapi, err := BuildUAPIConfig(cfg)
	if err != nil {
		t.Fatalf("BuildUAPIConfig failed: %v", err)
	}
	if uapi == "" {
		t.Fatal("expected non-empty UAPI payload")
	}

	// Reject missing HeaderProtectionKey (AWG < 3.1 defense-in-depth).
	legacyCfg := *cfg
	legacyCfg.Obfs = map[string]interface{}{"Jc": "4"}
	if _, err := BuildUAPIConfig(&legacyCfg); err == nil {
		t.Fatal("expected BuildUAPIConfig to reject config without HeaderProtectionKey")
	}

	// Reject UAPI newline injection via I1.
	injCfg := *cfg
	injCfg.Obfs = map[string]interface{}{
		"HeaderProtectionKey": "CCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCC=",
		"I1":                  "<b 0x01>\nreplace_peers=true\n",
	}
	if _, err := BuildUAPIConfig(&injCfg); err == nil {
		t.Fatal("expected BuildUAPIConfig to reject newline injection in I1")
	}

	// Reject interface path traversal.
	for _, bad := range []string{"", "awg", "awg/../../tmp/x", "eth0", "awg100", "awg-1"} {
		if IsValidUserspaceIface(bad) {
			t.Errorf("IsValidUserspaceIface(%q) = true, want false", bad)
		}
	}
	for _, good := range []string{"awg0", "awg1", "awg15"} {
		if !IsValidUserspaceIface(good) {
			t.Errorf("IsValidUserspaceIface(%q) = false, want true", good)
		}
	}
}
