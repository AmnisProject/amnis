// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package netstack

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

type mockCommander struct {
	calls [][]string
}

func (c *mockCommander) Run(_ context.Context, _ string, args ...string) ([]byte, error) {
	c.calls = append(c.calls, args)
	for _, arg := range args {
		if arg == "-C" || arg == "-D" {
			return []byte("Bad rule (does not exist)"), errors.New("exit status 1")
		}
	}
	return nil, nil
}

func TestFirewallManager_ApplyMangleRules_Snapshot(t *testing.T) {
	t.Parallel()
	mc := &mockCommander{}
	mgr := &iptablesManager{
		log:  logger.NewDiscard(),
		exec: mc,
	}

	if err := mgr.ApplyMangleRules(context.Background(), 0x64, "amnis_unlock"); err != nil {
		t.Fatalf("ApplyMangleRules failed: %v", err)
	}

	expected := []string{
		"-t mangle -N AMNIS_MANGLE",
		"-t mangle -N AMNIS_DEVICES",
		"-t mangle -C AMNIS_MANGLE -d 10.0.0.0/8 -j RETURN",
		"-t mangle -A AMNIS_MANGLE -d 10.0.0.0/8 -j RETURN",
		"-t mangle -C AMNIS_MANGLE -d 172.16.0.0/12 -j RETURN",
		"-t mangle -A AMNIS_MANGLE -d 172.16.0.0/12 -j RETURN",
		"-t mangle -C AMNIS_MANGLE -d 192.168.0.0/16 -j RETURN",
		"-t mangle -A AMNIS_MANGLE -d 192.168.0.0/16 -j RETURN",
		"-t mangle -C AMNIS_MANGLE -d 224.0.0.0/4 -j RETURN",
		"-t mangle -A AMNIS_MANGLE -d 224.0.0.0/4 -j RETURN",
		"-t mangle -C AMNIS_MANGLE -j CONNMARK --restore-mark --nfmask 0xff --ctmask 0xff",
		"-t mangle -A AMNIS_MANGLE -j CONNMARK --restore-mark --nfmask 0xff --ctmask 0xff",
		"-t mangle -C AMNIS_MANGLE -j AMNIS_DEVICES",
		"-t mangle -A AMNIS_MANGLE -j AMNIS_DEVICES",
		"-t mangle -C AMNIS_MANGLE -m mark --mark 0x0/0xff -m set --match-set amnis_unlock dst -j MARK --set-xmark 0x64/0xff",
		"-t mangle -A AMNIS_MANGLE -m mark --mark 0x0/0xff -m set --match-set amnis_unlock dst -j MARK --set-xmark 0x64/0xff",
		"-t mangle -C AMNIS_MANGLE -j CONNMARK --save-mark --nfmask 0xff --ctmask 0xff",
		"-t mangle -A AMNIS_MANGLE -j CONNMARK --save-mark --nfmask 0xff --ctmask 0xff",
		"-t mangle -C PREROUTING -j AMNIS_MANGLE",
		"-t mangle -I PREROUTING 1 -j AMNIS_MANGLE",
	}

	if len(mc.calls) != len(expected) {
		t.Fatalf("expected %d iptables calls, got %d", len(expected), len(mc.calls))
	}
	for i, call := range mc.calls {
		if actual := strings.Join(call, " "); actual != expected[i] {
			t.Errorf("call %d mismatch:\n  expected: %s\n  actual:   %s", i, expected[i], actual)
		}
	}
}

func TestFirewallManager_EnableMasquerade_And_Cleanup(t *testing.T) {
	t.Parallel()
	mc := &mockCommander{}
	mgr := &iptablesManager{log: logger.NewDiscard(), exec: mc}

	if err := mgr.EnableMasquerade(context.Background(), "awg0"); err != nil {
		t.Fatalf("EnableMasquerade failed: %v", err)
	}
	if err := mgr.Cleanup(context.Background()); err != nil {
		t.Fatalf("Cleanup failed: %v", err)
	}

	var foundFlush, foundDeleteChain, foundMasqDel, foundForwardDel, foundMSSClamp, foundMSSDel bool
	for _, call := range mc.calls {
		s := strings.Join(call, " ")
		switch s {
		case "-t mangle -F AMNIS_MANGLE":
			foundFlush = true
		case "-t mangle -X AMNIS_MANGLE":
			foundDeleteChain = true
		case "-t nat -D POSTROUTING -o awg0 -j MASQUERADE":
			foundMasqDel = true
		case "-t filter -D FORWARD -i awg0 -j ACCEPT":
			foundForwardDel = true
		case "-t mangle -I FORWARD 1 -o awg0 -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --clamp-mss-to-pmtu":
			foundMSSClamp = true
		case "-t mangle -D FORWARD -o awg0 -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --clamp-mss-to-pmtu":
			foundMSSDel = true
		}
	}
	if !foundFlush || !foundDeleteChain || !foundMasqDel || !foundForwardDel || !foundMSSClamp || !foundMSSDel {
		t.Errorf("incomplete firewall calls: flush=%v delChain=%v masq=%v fwd=%v mssClamp=%v mssDel=%v",
			foundFlush, foundDeleteChain, foundMasqDel, foundForwardDel, foundMSSClamp, foundMSSDel)
	}
}

func TestFirewallManager_ApplyMangleRules_ScopedToAnchorBridge(t *testing.T) {
	t.Parallel()
	mc := &mockCommander{}
	mgr := &iptablesManager{log: logger.NewDiscard(), exec: mc}
	mgr.SetAnchorBridge("br2")

	if err := mgr.ApplyMangleRules(context.Background(), 0x64, "amnis_unlock"); err != nil {
		t.Fatalf("ApplyMangleRules failed: %v", err)
	}

	var foundJump, foundForward bool
	for _, call := range mc.calls {
		s := strings.Join(call, " ")
		if s == "-t mangle -I PREROUTING 1 -i br2 -j AMNIS_MANGLE" {
			foundJump = true
		}
		if s == "-t filter -I FORWARD 1 -i br2 -o br0 -j ACCEPT" {
			foundForward = true
		}
	}
	if !foundJump || !foundForward {
		t.Errorf("expected scoped jump rule and br2<->br0 FORWARD rule")
	}
}

func TestFirewallManager_Errors(t *testing.T) {
	t.Parallel()
	mgr := &iptablesManager{log: logger.NewDiscard(), exec: &mockCommanderError{}}
	if err := mgr.ApplyMangleRules(context.Background(), 0x64, "set"); err == nil {
		t.Error("expected error from ApplyMangleRules when execution fails")
	}
}

type mockCommanderError struct{}

func (c *mockCommanderError) Run(_ context.Context, _ string, _ ...string) ([]byte, error) {
	return []byte("error"), errors.New("exit status 1")
}

func TestFirewallManager_MultiRouteKeepsSaveMarkAtTail(t *testing.T) {
	t.Parallel()
	mc := &mockCommander{}
	mgr := &iptablesManager{log: logger.NewDiscard(), exec: mc}

	if err := mgr.ApplyMangleRules(context.Background(), 0x64, "amnis_unlock"); err != nil {
		t.Fatalf("ApplyMangleRules route 1: %v", err)
	}
	if err := mgr.ApplyMangleRules(context.Background(), 0x65, "amnis_unlock_2"); err != nil {
		t.Fatalf("ApplyMangleRules route 2: %v", err)
	}

	foundRoute2Mark := false
	foundSaveMarkReposition := false
	for _, call := range mc.calls {
		s := strings.Join(call, " ")
		if s == "-t mangle -A AMNIS_MANGLE -m mark --mark 0x0/0xff -m set --match-set amnis_unlock_2 dst -j MARK --set-xmark 0x65/0xff" {
			foundRoute2Mark = true
		}
		if s == "-t mangle -D AMNIS_MANGLE -j CONNMARK --save-mark --nfmask 0xff --ctmask 0xff" {
			foundSaveMarkReposition = true
		}
	}
	if !foundRoute2Mark || !foundSaveMarkReposition {
		t.Fatalf("expected route 2 MARK rule (%v) and CONNMARK save-mark reposition (%v)", foundRoute2Mark, foundSaveMarkReposition)
	}
}

type flakyFlushCommander struct {
	calls        [][]string
	flushedOnce  bool
	createCounts int
}

func (c *flakyFlushCommander) Run(_ context.Context, _ string, args ...string) ([]byte, error) {
	c.calls = append(c.calls, args)
	joined := strings.Join(args, " ")
	if joined == "-t mangle -N AMNIS_MANGLE" {
		c.createCounts++
		return nil, nil
	}
	if slices.Contains(args, "-C") {
		return []byte("iptables: No chain/target/match by that name."), errors.New("exit status 1")
	}
	// Simulate KeeneticOS NDM wiping AMNIS_MANGLE right before the ipset MARK rule on attempt 1.
	if !c.flushedOnce && strings.Contains(joined, "--match-set amnis_unlock dst") && strings.Contains(joined, "-A AMNIS_MANGLE") {
		c.flushedOnce = true
		return []byte("iptables: No chain/target/match by that name."), errors.New("exit status 1")
	}
	return nil, nil
}

func TestFirewallManager_ApplyMangleRules_RetriesAfterNDMFlush_BUG04(t *testing.T) {
	t.Parallel()
	fc := &flakyFlushCommander{}
	mgr := &iptablesManager{
		log:        logger.NewDiscard(),
		exec:       fc,
		retryDelay: -1, // instant retry in unit test
	}

	if err := mgr.ApplyMangleRules(context.Background(), 0x64, "amnis_unlock"); err != nil {
		t.Fatalf("ApplyMangleRules should recover after NDM flush, got: %v", err)
	}
	if !fc.flushedOnce {
		t.Fatal("expected simulated NDM flush to trigger")
	}
	if fc.createCounts != 2 {
		t.Fatalf("expected AMNIS_MANGLE recreated on retry (2 times), got %d", fc.createCounts)
	}
}

type flakyTargetCommander struct {
	flushedOnce bool
	devCreates  int
}

func (c *flakyTargetCommander) Run(_ context.Context, _ string, args ...string) ([]byte, error) {
	joined := strings.Join(args, " ")
	if joined == "-t mangle -N AMNIS_DEVICES" {
		c.devCreates++
		return nil, nil
	}
	if slices.Contains(args, "-C") {
		return []byte("Bad rule"), errors.New("exit status 1")
	}
	// Simulate iptables v1.4.21 Kernel 4.9 error when NDM flushes AMNIS_DEVICES before -j AMNIS_DEVICES.
	if !c.flushedOnce && joined == "-t mangle -A AMNIS_MANGLE -j AMNIS_DEVICES" {
		c.flushedOnce = true
		return []byte("iptables v1.4.21: Couldn't load target `AMNIS_DEVICES':No such file or directory"), errors.New("exit status 2")
	}
	return nil, nil
}

func TestFirewallManager_ApplyMangleRules_RetriesOnCouldntLoadTarget_BUG08(t *testing.T) {
	t.Parallel()
	fc := &flakyTargetCommander{}
	mgr := &iptablesManager{
		log:        logger.NewDiscard(),
		exec:       fc,
		retryDelay: -1,
	}

	if err := mgr.ApplyMangleRules(context.Background(), 0x64, "amnis_unlock"); err != nil {
		t.Fatalf("ApplyMangleRules should recover from Couldn't load target, got: %v", err)
	}
	if !fc.flushedOnce || fc.devCreates != 2 {
		t.Fatalf("expected retry recreating AMNIS_DEVICES twice, got flushed=%v creates=%d", fc.flushedOnce, fc.devCreates)
	}
}

func TestFirewallManager_ApplyMangleRules_RetryFlushesChainAndKeepsSaveMarkLast_BUG09(t *testing.T) {
	t.Parallel()
	fc := &flakyFlushCommander{}
	mgr := &iptablesManager{
		log:        logger.NewDiscard(),
		exec:       fc,
		retryDelay: -1,
	}

	if err := mgr.ApplyMangleRules(context.Background(), 0x64, "amnis_unlock"); err != nil {
		t.Fatalf("ApplyMangleRules failed: %v", err)
	}

	flushIdx := -1
	lastMarkIdx := -1
	lastSaveIdx := -1
	for i, call := range fc.calls {
		s := strings.Join(call, " ")
		switch {
		case s == "-t mangle -F AMNIS_MANGLE":
			flushIdx = i
		case strings.Contains(s, "-A AMNIS_MANGLE") && strings.Contains(s, "-j MARK --set-xmark 0x64/0xff"):
			lastMarkIdx = i
		case s == "-t mangle -A AMNIS_MANGLE -j CONNMARK --save-mark --nfmask 0xff --ctmask 0xff":
			lastSaveIdx = i
		}
	}
	if flushIdx < 0 {
		t.Fatal("expected -F AMNIS_MANGLE before retry rebuild")
	}
	if lastMarkIdx < flushIdx || lastSaveIdx <= lastMarkIdx {
		t.Fatalf("expected deterministic order flush(%d) < mark(%d) < save-mark(%d)", flushIdx, lastMarkIdx, lastSaveIdx)
	}
}
