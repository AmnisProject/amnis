// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package netstack

import (
	"context"
	"strings"
	"testing"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

func TestFirewallManager_ApplySubnetRules_And_Cleanup(t *testing.T) {
	t.Parallel()
	mc := &mockCommander{}
	mgr := &iptablesManager{log: logger.NewDiscard(), exec: mc}

	rules := []SubnetRule{
		{CIDR: "10.50.0.0/16", RouteID: 1, Fwmark: 0x64},
		{CIDR: "172.20.0.0/16", RouteID: 2, Fwmark: 0x65},
	}
	if err := mgr.ApplySubnetRules(context.Background(), rules); err != nil {
		t.Fatalf("ApplySubnetRules failed: %v", err)
	}

	expected := []string{
		"-t mangle -N AMNIS_MANGLE",
		"-t mangle -N AMNIS_S2S",
		"-t mangle -F AMNIS_S2S",
		"-t mangle -A AMNIS_S2S -d 10.50.0.0/16 -j MARK --set-xmark 0x64/0xff",
		"-t mangle -A AMNIS_S2S -d 10.50.0.0/16 -j CONNMARK --save-mark --nfmask 0xff --ctmask 0xff",
		"-t mangle -A AMNIS_S2S -d 10.50.0.0/16 -j RETURN",
		"-t mangle -A AMNIS_S2S -d 172.20.0.0/16 -j MARK --set-xmark 0x65/0xff",
		"-t mangle -A AMNIS_S2S -d 172.20.0.0/16 -j CONNMARK --save-mark --nfmask 0xff --ctmask 0xff",
		"-t mangle -A AMNIS_S2S -d 172.20.0.0/16 -j RETURN",
		"-t mangle -C AMNIS_MANGLE -j AMNIS_S2S",
		"-t mangle -I AMNIS_MANGLE 1 -j AMNIS_S2S",
	}
	if len(mc.calls) != len(expected) {
		t.Fatalf("expected %d calls, got %d: %v", len(expected), len(mc.calls), mc.calls)
	}
	for i, call := range mc.calls {
		if got := strings.Join(call, " "); got != expected[i] {
			t.Errorf("call[%d] = %q, want %q", i, got, expected[i])
		}
	}

	// Clearing rules removes jump and deletes AMNIS_S2S chain.
	mc.calls = nil
	if err := mgr.ApplySubnetRules(context.Background(), nil); err != nil {
		t.Fatalf("ApplySubnetRules(nil) failed: %v", err)
	}
	var delJump, flushS2S, deleteS2S bool
	for _, call := range mc.calls {
		switch strings.Join(call, " ") {
		case "-t mangle -D AMNIS_MANGLE -j AMNIS_S2S":
			delJump = true
		case "-t mangle -F AMNIS_S2S":
			flushS2S = true
		case "-t mangle -X AMNIS_S2S":
			deleteS2S = true
		}
	}
	if !delJump || !flushS2S || !deleteS2S {
		t.Errorf("cleanup missing calls: delJump=%v flush=%v delete=%v", delJump, flushS2S, deleteS2S)
	}
}
