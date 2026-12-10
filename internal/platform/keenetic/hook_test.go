// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package keenetic

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestInstallNDMHook_GeneratesExecutableScript(t *testing.T) {
	dst := t.TempDir() + "/100-amnis-dns"
	oldDst := ndmHookDst
	ndmHookDst = dst
	t.Cleanup(func() { ndmHookDst = oldDst })

	ctx := context.Background()
	cfg := HookConfig{Bridge: "Bridge0", Port: 9753, Mode: "standalone", VPNIface: "Amnis_vpn0"}

	if err := InstallNDMHook(ctx, cfg); err != nil {
		t.Fatalf("InstallNDMHook: %v", err)
	}

	info, err := os.Stat(dst)
	if err != nil {
		t.Fatalf("hook not found: %v", err)
	}
	if info.Mode()&0o111 == 0 {
		t.Error("hook is not executable")
	}

	raw, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("read hook: %v", err)
	}
	script := string(raw)
	for _, want := range []string{
		`AMNIS_BRIDGE="br0"`,
		`AMNIS_DNS_PORT="9753"`,
		`AMNIS_MODE="standalone"`,
		`AMNIS_VPN_IFACE="Amnis_vpn0"`,
		`amnis_is_running()`,
		`[ "${AMNIS_MODE}" != "paused" ] && amnis_is_running`,
		`TCPMSS --clamp-mss-to-pmtu`,
		`iptables -w`,
		`! -s 127.0.0.0/8`,
		`127.0.0.1:${AMNIS_DNS_PORT}`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("hook missing %q", want)
		}
	}
}

func TestInstallNDMHook_Validation(t *testing.T) {
	dst := t.TempDir() + "/100-amnis-dns"
	oldDst := ndmHookDst
	ndmHookDst = dst
	t.Cleanup(func() { ndmHookDst = oldDst })

	bad := []HookConfig{
		{Bridge: "br0;rm -rf /", Port: 9753, Mode: "standalone"},
		{Bridge: "br0", Port: 9753, Mode: "invalid"},
		{Bridge: "br0", Port: 9753, Mode: "standalone", VPNIface: "awg0;id"},
		{Bridge: "br0", Port: 70000, Mode: "standalone"},
	}
	for _, cfg := range bad {
		if err := InstallNDMHook(context.Background(), cfg); err == nil {
			t.Errorf("expected validation error for %+v", cfg)
		}
	}
}

func TestRemoveNDMHook_RemovesFile(t *testing.T) {
	dst := t.TempDir() + "/100-amnis-dns"
	if err := os.WriteFile(dst, []byte("x"), 0o755); err != nil {
		t.Fatalf("setup: %v", err)
	}

	oldDst := ndmHookDst
	ndmHookDst = dst
	t.Cleanup(func() { ndmHookDst = oldDst })

	RemoveNDMHook(context.Background())

	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Error("expected hook to be removed")
	}
}
