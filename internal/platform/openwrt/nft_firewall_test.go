// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package openwrt

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
)

func TestNFTFirewallManager_FullRulesetLifecycle(t *testing.T) {
	t.Parallel()
	fc := &fakeCommander{}
	fw := NewNFTFirewallManager(logger.NewDiscard())
	fw.exec = fc
	fw.fw4IncludePath = filepath.Join(t.TempDir(), "100-amnis-vpn.nft")
	fw.fw4InputIncludePath = filepath.Join(t.TempDir(), "100-amnis-vpn-input.nft")

	ctx := context.Background()
	fw.SetAnchorBridge("br-lan")

	if err := fw.ApplyMangleRules(ctx, 0x64, "amnis_unlock"); err != nil {
		t.Fatalf("ApplyMangleRules(1): %v", err)
	}
	if err := fw.ApplyMangleRules(ctx, 0x65, "amnis_unlock_2"); err != nil {
		t.Fatalf("ApplyMangleRules(2): %v", err)
	}
	if err := fw.ApplySubnetRules(ctx, []netstack.SubnetRule{
		{CIDR: "10.20.0.0/16", RouteID: 1, Fwmark: 0x64, AllowInbound: true},
	}); err != nil {
		t.Fatalf("ApplySubnetRules: %v", err)
	}
	backend, err := fw.ApplyDeviceRules(ctx, nil, []netstack.DeviceRule{
		{MAC: "AA:BB:CC:DD:EE:FF", Mode: "direct"},
		{MAC: "11:22:33:44:55:66", Mode: "full_vpn", RouteID: 1, Fwmark: 0x64},
	})
	if err != nil {
		t.Fatalf("ApplyDeviceRules: %v", err)
	}
	if backend != BackendNFTEther {
		t.Errorf("backend = %q, want %q", backend, BackendNFTEther)
	}
	if err := fw.SetBlockQUIC(ctx, true); err != nil {
		t.Fatalf("SetBlockQUIC: %v", err)
	}
	if err := fw.EnableMasquerade(ctx, "awg0"); err != nil {
		t.Fatalf("EnableMasquerade: %v", err)
	}
	if err := fw.SyncDeviceAccounting(ctx, "awg0", []string{"192.168.1.50"}); err != nil {
		t.Fatalf("SyncDeviceAccounting: %v", err)
	}

	var combined strings.Builder
	combined.WriteString("add table inet fw4\nadd chain inet fw4 forward\n")
	for _, c := range fc.calls {
		combined.WriteString(c.stdin)
	}
	all := combined.String()
	for _, want := range []string{
		`iifname != "br-lan" return`,
		`jump amnis_s2s`,
		`ct mark & 0xff == 0x64 meta mark set meta mark & 0xffffff00 | 0x64`,
		`ip daddr @amnis_unlock meta mark set meta mark & 0xffffff00 | 0x64`,
		`ip daddr @amnis_unlock_2 meta mark set meta mark & 0xffffff00 | 0x65`,
		`meta mark & 0xff == 0x64 ct mark set ct mark & 0xffffff00 | 0x64`,
		`ip daddr 10.20.0.0/16 meta mark set meta mark & 0xffffff00 | 0x64 ct mark set ct mark & 0xffffff00 | 0x64 accept`,
		`ether saddr aa:bb:cc:dd:ee:ff accept`,
		`ether saddr 11:22:33:44:55:66 meta mark set meta mark & 0xffffff00 | 0x64`,
		`udp dport 443 meta mark & 0xff != 0 reject with icmpx type port-unreachable`,
		`oifname "awg0" tcp flags syn / syn,rst tcp option maxseg size set rt mtu`,
		`oifname "awg0" masquerade`,
		`iifname "awg0" ip saddr 10.20.0.0/16 oifname "br-lan" accept`,
		`comment "rx:192.168.1.50"`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("generated nft scripts missing %q", want)
		}
	}

	// Validate generated nftables script against the real kernel nft parser if unshare+nft are available.
	if _, nftErr := exec.LookPath("nft"); nftErr == nil {
		if _, unshareErr := exec.LookPath("unshare"); unshareErr == nil {
			cmd := exec.CommandContext(ctx, "unshare", "-r", "-n", "nft", "-c", "-f", "-")
			cmd.Stdin = strings.NewReader(all)
			if out, kErr := cmd.CombinedOutput(); kErr != nil {
				// Skip only if user namespaces are restricted in the test environment.
				if !strings.Contains(string(out), "Operation not permitted") {
					t.Fatalf("kernel nft -c syntax check failed: %v\noutput:\n%s", kErr, string(out))
				}
			}
		}
	}

	incBytes, rErr := os.ReadFile(fw.fw4IncludePath)
	if rErr != nil {
		t.Fatalf("read fw4 include: %v", rErr)
	}
	if !strings.Contains(string(incBytes), `iifname "awg0" ip saddr 10.20.0.0/16 oifname "br-lan" accept comment "amnis-vpn"`) {
		t.Errorf("fw4 include missing inbound S2S accept rule:\n%s", string(incBytes))
	}

	if err := fw.Cleanup(ctx); err != nil {
		t.Fatalf("Cleanup: %v", err)
	}
	last := fc.calls[len(fc.calls)-1]
	if last.name != "nft" || strings.Join(last.args, " ") != "delete table inet amnis" {
		t.Fatalf("unexpected Cleanup command: %+v", last)
	}
}

func TestParseNFTAccountingOutput(t *testing.T) {
	t.Parallel()
	raw := `table inet amnis {
	chain amnis_acct {
		iifname "awg0" ip daddr 192.168.1.50 counter packets 10 bytes 12345 comment "rx:192.168.1.50"
		oifname "awg0" ip saddr 192.168.1.50 counter packets 8 bytes 6789 comment "tx:192.168.1.50"
	}
}
`
	stats := parseNFTAccountingOutput(raw)
	got := stats["192.168.1.50"]
	if got.VPNRxBytes != 12345 || got.VPNTxBytes != 6789 {
		t.Fatalf("got %+v, want rx=12345 tx=6789", got)
	}
}

func TestNFTFirewallManager_S2STeardownAndRouterInput_A5(t *testing.T) {
	t.Parallel()
	fc := &fakeCommander{}
	fw := NewNFTFirewallManager(logger.NewDiscard())
	fw.exec = fc
	tmp := t.TempDir()
	fw.fw4IncludePath = filepath.Join(tmp, "100-amnis-vpn.nft")
	fw.fw4InputIncludePath = filepath.Join(tmp, "100-amnis-vpn-input.nft")

	ctx := context.Background()
	fw.SetAnchorBridge("br-lan")

	// Apply S2S rule with explicit iface while masqIfaces is empty (native/system-like state).
	if err := fw.ApplySubnetRules(ctx, []netstack.SubnetRule{
		{CIDR: "10.200.20.0/24", RouteID: 1, Fwmark: 0x64, AllowInbound: true, AllowRouterInput: true, Iface: "awg0"},
	}); err != nil {
		t.Fatalf("ApplySubnetRules(add): %v", err)
	}
	if data, err := os.ReadFile(fw.fw4IncludePath); err != nil || !strings.Contains(string(data), `ip saddr 10.200.20.0/24 oifname "br-lan" accept`) {
		t.Fatalf("fw4 forward include missing rule: err=%v data=%q", err, string(data))
	}
	if data, err := os.ReadFile(fw.fw4InputIncludePath); err != nil || !strings.Contains(string(data), `iifname "awg0" ip saddr 10.200.20.0/24 accept comment "amnis-vpn-in"`) {
		t.Fatalf("fw4 input include missing rule: err=%v data=%q", err, string(data))
	}

	// Clearing all S2S rules with empty masqIfaces MUST remove both fw4 include files and flush forward chain.
	fc.calls = nil
	if err := fw.ApplySubnetRules(ctx, nil); err != nil {
		t.Fatalf("ApplySubnetRules(nil): %v", err)
	}
	if _, err := os.Stat(fw.fw4IncludePath); !os.IsNotExist(err) {
		t.Fatalf("expected fw4 forward include removed after S2S teardown, err=%v", err)
	}
	if _, err := os.Stat(fw.fw4InputIncludePath); !os.IsNotExist(err) {
		t.Fatalf("expected fw4 input include removed after S2S teardown, err=%v", err)
	}
	var flushedForward bool
	for _, c := range fc.calls {
		if strings.Contains(c.stdin, "flush chain inet amnis forward") {
			flushedForward = true
		}
	}
	if !flushedForward {
		t.Fatalf("expected forward chain rebuilt/flushed when clearing last S2S rule")
	}
}
