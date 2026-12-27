// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package netstack

import (
	"context"
	"errors"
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

type flakyS2SCommander struct {
	flushedOnce bool
	s2sCreates  int
}

func (c *flakyS2SCommander) Run(_ context.Context, _ string, args ...string) ([]byte, error) {
	joined := strings.Join(args, " ")
	if joined == "-t mangle -N AMNIS_S2S" {
		c.s2sCreates++
		return nil, nil
	}
	if strings.Contains(joined, " -C ") {
		return []byte("Bad rule"), errors.New("exit status 1")
	}
	if !c.flushedOnce && strings.Contains(joined, "-A AMNIS_S2S -d 10.200.20.0/24 -j RETURN") {
		c.flushedOnce = true
		return []byte("iptables: No chain/target/match by that name."), errors.New("exit status 1")
	}
	return nil, nil
}

func TestFirewallManager_ApplySubnetRules_RetriesAfterNDMFlush_BUG08(t *testing.T) {
	t.Parallel()
	fc := &flakyS2SCommander{}
	mgr := &iptablesManager{
		log:        logger.NewDiscard(),
		exec:       fc,
		retryDelay: -1,
	}

	rules := []SubnetRule{{CIDR: "10.200.20.0/24", RouteID: 1, Fwmark: 0x64}}
	if err := mgr.ApplySubnetRules(context.Background(), rules); err != nil {
		t.Fatalf("ApplySubnetRules should recover after NDM flush, got: %v", err)
	}
	if !fc.flushedOnce || fc.s2sCreates != 2 {
		t.Fatalf("expected AMNIS_S2S recreated on retry (2 times), got flushed=%v creates=%d", fc.flushedOnce, fc.s2sCreates)
	}
}
