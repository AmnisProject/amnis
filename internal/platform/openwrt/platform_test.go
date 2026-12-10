// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package openwrt

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

func TestDNSInterceptor_InstallAndRemove(t *testing.T) {
	t.Parallel()
	fc := &fakeCommander{}
	var routeLocalBridge string
	d := NewDNSInterceptor(logger.NewDiscard())
	d.exec = fc
	d.enableRouteLocalfn = func(bridge string) error {
		routeLocalBridge = bridge
		return nil
	}

	ctx := context.Background()
	if err := d.InstallHook(ctx, "br-lan", 9753); err != nil {
		t.Fatalf("InstallHook: %v", err)
	}
	if routeLocalBridge != "br-lan" {
		t.Fatalf("route_localnet bridge = %q, want br-lan", routeLocalBridge)
	}
	if len(fc.calls) != 1 {
		t.Fatalf("expected 1 nft call, got %d", len(fc.calls))
	}
	script := fc.calls[0].stdin
	for _, want := range []string{
		`type nat hook prerouting priority dstnat - 10; policy accept;`,
		`iifname "br-lan" meta nfproto ipv4 udp dport 53 dnat ip to 127.0.0.1:9753`,
		`iifname "br-lan" meta nfproto ipv4 tcp dport 53 dnat ip to 127.0.0.1:9753`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("DNS hook script missing %q:\n%s", want, script)
		}
	}

	if err := d.RemoveHook(ctx); err != nil {
		t.Fatalf("RemoveHook: %v", err)
	}
	last := fc.calls[len(fc.calls)-1]
	if last.name != "nft" || strings.Join(last.args, " ") != "delete chain inet amnis amnis_dns_dstnat" {
		t.Fatalf("unexpected RemoveHook command: %+v", last)
	}
}

func TestHostDiscovery_MergesLeasesARPAndUbus(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	leasesPath := filepath.Join(tmp, "dhcp.leases")
	arpPath := filepath.Join(tmp, "arp")

	leases := "1733250000 aa:bb:cc:dd:ee:01 192.168.1.101 laptop *\n" +
		"1733250000 aa:bb:cc:dd:ee:02 192.168.1.102 * *\n"
	arp := "IP address       HW type     Flags       HW address            Mask     Device\n" +
		"192.168.1.101    0x1         0x2         aa:bb:cc:dd:ee:01     *        br-lan\n" +
		"192.168.1.103    0x1         0x2         aa:bb:cc:dd:ee:03     *        br-lan\n" +
		"192.168.1.104    0x1         0x0         00:00:00:00:00:00     *        br-lan\n"
	if err := os.WriteFile(leasesPath, []byte(leases), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(arpPath, []byte(arp), 0o644); err != nil {
		t.Fatal(err)
	}

	ubusJSON := `{"AA:BB:CC:DD:EE:02":{"name":"AppleTV","ipaddrs":["192.168.1.102"]}}`
	hd := &HostDiscovery{
		leasesPath: leasesPath,
		arpPath:    arpPath,
		exec: &fakeCommander{
			handler: func(name string, _ []string, _ string) ([]byte, error) {
				if name == "ubus" {
					return []byte(ubusJSON), nil
				}
				return nil, errors.New("unexpected")
			},
		},
	}

	hosts, err := hd.ListHotspotHosts(context.Background())
	if err != nil {
		t.Fatalf("ListHotspotHosts: %v", err)
	}
	if len(hosts) != 3 {
		t.Fatalf("expected 3 hosts, got %d: %+v", len(hosts), hosts)
	}
	byMAC := make(map[string]string, len(hosts))
	activeByMAC := make(map[string]bool, len(hosts))
	for _, h := range hosts {
		byMAC[h.MAC] = h.Name
		activeByMAC[h.MAC] = h.Active
	}
	if byMAC["aa:bb:cc:dd:ee:01"] != "laptop" || !activeByMAC["aa:bb:cc:dd:ee:01"] {
		t.Errorf("unexpected host 01: name=%q active=%v", byMAC["aa:bb:cc:dd:ee:01"], activeByMAC["aa:bb:cc:dd:ee:01"])
	}
	if byMAC["aa:bb:cc:dd:ee:02"] != "AppleTV" {
		t.Errorf("expected ubus enriched name AppleTV, got %q", byMAC["aa:bb:cc:dd:ee:02"])
	}
	if !activeByMAC["aa:bb:cc:dd:ee:03"] {
		t.Errorf("expected static ARP host 03 active")
	}
}

func TestProcdService_InstallSyncAndActions(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	initPath := filepath.Join(tmp, "etc", "init.d", "amnis")
	fc := &fakeCommander{}
	svc := &ProcdService{
		initPath: initPath,
		exec:     fc,
		log:      logger.NewDiscard(),
	}

	ctx := context.Background()
	if svc.IsInstalled() {
		t.Fatal("expected not installed initially")
	}
	if err := svc.Install(ctx); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if !svc.IsInstalled() {
		t.Fatal("expected installed after Install")
	}
	raw, err := os.ReadFile(initPath)
	if err != nil || !strings.Contains(string(raw), "USE_PROCD=1") {
		t.Fatalf("unexpected init script content: err=%v content=%q", err, string(raw))
	}

	// SyncIfExists updates modified file.
	if err := os.WriteFile(initPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := svc.SyncIfExists(ctx); err != nil {
		t.Fatalf("SyncIfExists: %v", err)
	}
	raw2, _ := os.ReadFile(initPath)
	if !strings.Contains(string(raw2), "USE_PROCD=1") {
		t.Fatal("SyncIfExists did not restore canonical init script")
	}

	if err := svc.Restart(ctx); err != nil {
		t.Fatalf("Restart: %v", err)
	}
	if len(fc.calls) != 1 || fc.calls[0].name != initPath || fc.calls[0].args[0] != "restart" {
		t.Fatalf("unexpected Restart call: %+v", fc.calls)
	}
	if err := svc.Remove(ctx); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if svc.IsInstalled() {
		t.Fatal("expected removed after Remove")
	}
}
