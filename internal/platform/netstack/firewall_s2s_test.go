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
		"-t mangle -A AMNIS_S2S -d 10.50.0.0/16 -j ACCEPT",
		"-t mangle -A AMNIS_S2S -d 172.20.0.0/16 -j MARK --set-xmark 0x65/0xff",
		"-t mangle -A AMNIS_S2S -d 172.20.0.0/16 -j CONNMARK --save-mark --nfmask 0xff --ctmask 0xff",
		"-t mangle -A AMNIS_S2S -d 172.20.0.0/16 -j ACCEPT",
		"-t mangle -C AMNIS_MANGLE -j AMNIS_S2S",
		"-t mangle -I AMNIS_MANGLE 1 -j AMNIS_S2S",
		"-t mangle -C OUTPUT -j AMNIS_S2S",
		"-t mangle -I OUTPUT 1 -j AMNIS_S2S",
		"-t filter -D AMNIS_FORWARD -j AMNIS_S2S_IN",
		"-t filter -F AMNIS_S2S_IN",
		"-t filter -X AMNIS_S2S_IN",
		"-t filter -D AMNIS_INPUT -j AMNIS_S2S_ROUTER_IN",
		"-t filter -F AMNIS_S2S_ROUTER_IN",
		"-t filter -X AMNIS_S2S_ROUTER_IN",
		"-t filter -D INPUT -j AMNIS_INPUT",
		"-t filter -F AMNIS_INPUT",
		"-t filter -X AMNIS_INPUT",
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
	if !c.flushedOnce && strings.Contains(joined, "-A AMNIS_S2S -d 10.200.20.0/24 -j ACCEPT") {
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

func TestFirewallManager_ApplySubnetRules_InboundNativeAndUserspace_BUG11(t *testing.T) {
	t.Parallel()
	mc := &mockCommander{}
	mgr := &iptablesManager{log: logger.NewDiscard(), exec: mc, anchorBridge: "br0"}

	rules := []SubnetRule{
		{CIDR: "10.200.20.0/24", RouteID: 1, Fwmark: 0x64, AllowInbound: true, Iface: "nwg1"},
		{CIDR: "10.8.1.0/24", RouteID: 1, Fwmark: 0x64, AllowInbound: false, Iface: "nwg1"},
	}
	if err := mgr.ApplySubnetRules(context.Background(), rules); err != nil {
		t.Fatalf("ApplySubnetRules failed: %v", err)
	}

	var gotForwardJump, gotInboundAccept, gotS2SInJump, gotDisallowed bool
	for _, call := range mc.calls {
		cmd := strings.Join(call, " ")
		switch cmd {
		case "-t filter -I FORWARD 1 -j AMNIS_FORWARD":
			gotForwardJump = true
		case "-t filter -A AMNIS_S2S_IN -i nwg1 -s 10.200.20.0/24 -o br0 -j ACCEPT":
			gotInboundAccept = true
		case "-t filter -A AMNIS_FORWARD -j AMNIS_S2S_IN":
			gotS2SInJump = true
		case "-t filter -A AMNIS_S2S_IN -i nwg1 -s 10.8.1.0/24 -o br0 -j ACCEPT":
			gotDisallowed = true
		}
	}
	if !gotForwardJump || !gotInboundAccept || !gotS2SInJump {
		t.Fatalf("missing inbound S2S rules: fwdJump=%v accept=%v s2sInJump=%v calls=%v",
			gotForwardJump, gotInboundAccept, gotS2SInJump, mc.calls)
	}
	if gotDisallowed {
		t.Fatalf("outbound-only S2S rule 10.8.1.0/24 must NOT get inbound ACCEPT")
	}

	// Clearing rules cleans up AMNIS_S2S_IN as well.
	mc.calls = nil
	if err := mgr.ApplySubnetRules(context.Background(), nil); err != nil {
		t.Fatalf("ApplySubnetRules(nil) failed: %v", err)
	}
	var delInJump, flushIn, delIn bool
	for _, call := range mc.calls {
		switch strings.Join(call, " ") {
		case "-t filter -D AMNIS_FORWARD -j AMNIS_S2S_IN":
			delInJump = true
		case "-t filter -F AMNIS_S2S_IN":
			flushIn = true
		case "-t filter -X AMNIS_S2S_IN":
			delIn = true
		}
	}
	if !delInJump || !flushIn || !delIn {
		t.Fatalf("inbound S2S cleanup missing: delJump=%v flush=%v del=%v", delInJump, flushIn, delIn)
	}
}

func TestFirewallManager_ApplySubnetRules_RouterInputAndUnresolvedIface_A5(t *testing.T) {
	t.Parallel()
	mc := &mockCommander{}
	mgr := &iptablesManager{log: logger.NewDiscard(), exec: mc, anchorBridge: "br0"}

	// Opt-in router INPUT installs AMNIS_INPUT -> AMNIS_S2S_ROUTER_IN with scoped ACCEPT.
	rules := []SubnetRule{
		{CIDR: "10.200.20.0/24", RouteID: 1, Fwmark: 0x64, AllowInbound: true, AllowRouterInput: true, Iface: "nwg0"},
	}
	if err := mgr.ApplySubnetRules(context.Background(), rules); err != nil {
		t.Fatalf("ApplySubnetRules failed: %v", err)
	}
	var gotInputJump, gotRouterAccept, gotRouterChainJump bool
	for _, call := range mc.calls {
		switch strings.Join(call, " ") {
		case "-t filter -I INPUT 1 -j AMNIS_INPUT":
			gotInputJump = true
		case "-t filter -A AMNIS_S2S_ROUTER_IN -i nwg0 -s 10.200.20.0/24 -j ACCEPT":
			gotRouterAccept = true
		case "-t filter -A AMNIS_INPUT -j AMNIS_S2S_ROUTER_IN":
			gotRouterChainJump = true
		}
	}
	if !gotInputJump || !gotRouterAccept || !gotRouterChainJump {
		t.Fatalf("missing router INPUT rules: inputJump=%v accept=%v chainJump=%v", gotInputJump, gotRouterAccept, gotRouterChainJump)
	}

	// Unresolved interface on native/system MUST NOT silently tear down existing AMNIS_S2S_IN.
	mc.calls = nil
	if err := mgr.ApplySubnetRules(context.Background(), []SubnetRule{
		{CIDR: "10.200.20.0/24", RouteID: 1, Fwmark: 0x64, AllowInbound: true, AllowRouterInput: true},
	}); err != nil {
		t.Fatalf("ApplySubnetRules with empty iface failed: %v", err)
	}
	for _, call := range mc.calls {
		cmd := strings.Join(call, " ")
		if cmd == "-t filter -X AMNIS_S2S_IN" || cmd == "-t filter -X AMNIS_S2S_ROUTER_IN" {
			t.Fatalf("unresolved iface must not delete existing S2S inbound chains: %q", cmd)
		}
	}
}
