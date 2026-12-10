// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package netstack

import (
	"context"
	"testing"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

func TestParseAccountingOutput_TargetlessVPNRules(t *testing.T) {
	t.Parallel()

	sample := `Chain AMNIS_ACCT (2 references)
    pkts      bytes target     prot opt in     out     source               destination
    1200    1540000            all  --  awg0   *       0.0.0.0/0            192.168.1.42
     800     240000            all  --  *      awg0    192.168.1.42         0.0.0.0/0
      50      45000            all  --  nwg0   *       0.0.0.0/0            192.168.1.50
      25      12000            all  --  *      nwg0    192.168.1.50         0.0.0.0/0
`
	got := parseAccountingOutput(sample)
	if got["192.168.1.42"].VPNRxBytes != 1540000 || got["192.168.1.42"].VPNTxBytes != 240000 {
		t.Fatalf("unexpected 192.168.1.42 traffic: %+v", got["192.168.1.42"])
	}
	if got["192.168.1.50"].VPNRxBytes != 45000 || got["192.168.1.50"].VPNTxBytes != 12000 {
		t.Fatalf("unexpected 192.168.1.50 traffic: %+v", got["192.168.1.50"])
	}
}

func TestFirewallManager_SyncDeviceAccounting(t *testing.T) {
	t.Parallel()

	mc := &mockCommander{}
	mgr := &iptablesManager{log: logger.NewDiscard(), exec: mc}
	if err := mgr.SyncDeviceAccounting(context.Background(), "awg0", []string{"192.168.1.42", "bad-ip"}); err != nil {
		t.Fatalf("SyncDeviceAccounting() error = %v", err)
	}
	if len(mc.calls) == 0 {
		t.Fatal("expected iptables calls for AMNIS_ACCT")
	}
}
