// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package devices

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestConntrackAccountant_FastNATDeltasAndStateTransitions(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	ctPath := filepath.Join(dir, "nf_conntrack")

	sample1 := "" +
		// Direct WAN flow (mark=0) must be ignored.
		"ipv4     2 tcp      6 1191 ESTABLISHED src=192.168.1.181 dst=1.1.1.1 sport=40000 dport=443 packets=500 bytes=50000 src=1.1.1.1 dst=198.51.100.10 sport=443 dport=40000 packets=900 bytes=900000 [ASSURED] [FASTNAT] mark=0 nmark=0 sc=0 mac=aa:bb:cc:dd:ee:01 use=2\n" +
		// Native nwg0 FastNAT TCP flow (mark=100) for lan-workstation.
		"ipv4     2 tcp      6 1191 ESTABLISHED src=192.168.1.181 dst=203.0.113.51 sport=57936 dport=443 packets=100 bytes=10000 src=203.0.113.51 dst=10.200.10.2 sport=443 dport=57936 packets=500 bytes=500000 [ASSURED] [FASTNAT] [RTCACHE o35/r43] mark=100 nmark=0 sc=0 ifw=43 ifl=35 mac=aa:bb:cc:dd:ee:01 slan attrs= use=3\n" +
		// Multi-profile UDP flow (mark=101) without mac= (fallback to LAN IP).
		"ipv4     2 udp      17 154 src=192.168.1.20 dst=203.0.113.4 sport=64346 dport=443 packets=16 bytes=2000 src=203.0.113.4 dst=10.200.10.2 sport=443 dport=64346 packets=13 bytes=8000 [ASSURED] [FASTNAT] mark=101 nmark=0 sc=0 nomac use=2\n" +
		// Loopback flow must be ignored even if marked.
		"ipv4     2 udp      17 154 src=127.0.0.1 dst=127.0.0.1 sport=51111 dport=53 packets=4 bytes=200 src=127.0.0.1 dst=127.0.0.1 sport=53 dport=51111 packets=4 bytes=500 [ASSURED] mark=100 use=2\n"

	if err := os.WriteFile(ctPath, []byte(sample1), 0o600); err != nil {
		t.Fatalf("write sample1: %v", err)
	}

	acct := NewConntrackAccountant(ctPath)
	if !acct.Available() {
		t.Fatalf("expected Available()=true")
	}
	if err := acct.Sample(); err != nil {
		t.Fatalf("Sample #1: %v", err)
	}

	// Sample #2: TCP flow transitions ESTABLISHED -> TIME_WAIT and grows by +2500 TX / +250000 RX;
	// UDP flow disappears (evicted) and a new TCP flow opens for the same MAC.
	sample2 := "" +
		"ipv4     2 tcp      6 89 TIME_WAIT src=192.168.1.181 dst=203.0.113.51 sport=57936 dport=443 packets=120 bytes=12500 src=203.0.113.51 dst=10.200.10.2 sport=443 dport=57936 packets=750 bytes=750000 [ASSURED] [FASTNAT] [RTCACHE o35/r43] mark=100 nmark=0 sc=0 ifw=43 ifl=35 mac=aa:bb:cc:dd:ee:01 slan attrs= use=2\n" +
		"ipv4     2 tcp      6 1190 ESTABLISHED src=192.168.1.181 dst=198.51.100.40 sport=58001 dport=443 packets=10 bytes=1500 src=198.51.100.40 dst=10.200.10.2 sport=443 dport=58001 packets=40 bytes=40000 [ASSURED] [FASTNAT] mark=100 nmark=0 sc=0 mac=AA:BB:CC:DD:EE:01 use=2\n"

	if err := os.WriteFile(ctPath, []byte(sample2), 0o600); err != nil {
		t.Fatalf("write sample2: %v", err)
	}
	if err := acct.Sample(); err != nil {
		t.Fatalf("Sample #2: %v", err)
	}

	// Sample #3: sport=58001 reused with smaller byte counters (new connection) -> full new bytes counted.
	sample3 := "" +
		"ipv4     2 tcp      6 1190 ESTABLISHED src=192.168.1.181 dst=198.51.100.40 sport=58001 dport=443 packets=5 bytes=500 src=198.51.100.40 dst=10.200.10.2 sport=443 dport=58001 packets=8 bytes=6000 [ASSURED] [FASTNAT] mark=100 nmark=0 sc=0 mac=aa:bb:cc:dd:ee:01 use=2\n"

	if err := os.WriteFile(ctPath, []byte(sample3), 0o600); err != nil {
		t.Fatalf("write sample3: %v", err)
	}
	if err := acct.Sample(); err != nil {
		t.Fatalf("Sample #3: %v", err)
	}

	got, err := acct.ReadDeviceAccounting(context.Background())
	if err != nil {
		t.Fatalf("ReadDeviceAccounting: %v", err)
	}

	// Expected for aa:bb:cc:dd:ee:01:
	//   Flow 1: 10000 + 2500 = 12500 TX; 500000 + 250000 = 750000 RX (NO double-count on TIME_WAIT!)
	//   Flow 2: 1500 + 500 (reused port) = 2000 TX; 40000 + 6000 = 46000 RX
	//   Total:  14500 TX, 796000 RX
	pc := got["aa:bb:cc:dd:ee:01"]
	if pc.VPNTxBytes != 14500 || pc.VPNRxBytes != 796000 {
		t.Fatalf("aa:bb:cc:dd:ee:01 = %+v, want TX=14500 RX=796000", pc)
	}

	// Expected for 192.168.1.20 (nomac fallback, mark=101, evicted after sample #1, retained in totals):
	fallback := got["192.168.1.20"]
	if fallback.VPNTxBytes != 2000 || fallback.VPNRxBytes != 8000 {
		t.Fatalf("192.168.1.20 = %+v, want TX=2000 RX=8000", fallback)
	}

	if _, hasLoopback := got["127.0.0.1"]; hasLoopback {
		t.Fatalf("loopback IP must not be accounted")
	}

	// Verify stale flows were evicted (only 1 active flow in sample3).
	acct.mu.Lock()
	activeFlows := len(acct.flows)
	acct.mu.Unlock()
	if activeFlows != 1 {
		t.Fatalf("activeFlows = %d, want 1 after stale eviction", activeFlows)
	}
}
