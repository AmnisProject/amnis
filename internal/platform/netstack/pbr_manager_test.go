// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package netstack_test

import (
	"context"
	"errors"
	"testing"

	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
	"github.com/AmnisProject/amnis/internal/testutil/netstacktest"
)

func TestPBRManager_Industrial(t *testing.T) {
	t.Parallel()
	l := logger.NewDiscard()
	ctx := context.Background()

	t.Run("Apply Logic with Kill-switch and CONNMARK", func(t *testing.T) {
		t.Parallel()
		mock := netstacktest.NewMockManager()
		mgr := netstack.NewPBRManager(l, mock.Network(), mock.Firewall())

		cfg := netstack.PBRConfig{
			TableID:   100,
			Fwmark:    0x64,
			Priority:  90,
			Interface: "nwg0",
		}

		if err := mgr.Apply(ctx, cfg); err != nil {
			t.Fatalf("Apply failed: %v", err)
		}

		if len(mock.NetMock.Rules) != 1 || mock.NetMock.Rules[0].Mark != 0x64 || mock.NetMock.Rules[0].Mask != 0xff {
			t.Errorf("unexpected rules: %+v", mock.NetMock.Rules)
		}
		if len(mock.NetMock.Routes) != 2 || mock.NetMock.Routes[0].Type != netstack.RouteUnicast || mock.NetMock.Routes[1].Type != netstack.RouteProhibit {
			t.Errorf("unexpected routes: %+v", mock.NetMock.Routes)
		}
		if len(mock.FirewallMock.AppliedRules) != 1 || mock.FirewallMock.AppliedRules[0] != "mark:0x64,set:amnis_unlock" {
			t.Errorf("unexpected firewall rules: %v", mock.FirewallMock.AppliedRules)
		}

		st, err := mgr.Status(ctx)
		if err != nil || !st.IsActive || st.Fwmark != 0x64 || st.Interface != "nwg0" {
			t.Errorf("unexpected status: %+v err=%v", st, err)
		}

		if err := mgr.Cleanup(ctx); err != nil {
			t.Fatalf("Cleanup failed: %v", err)
		}
		if mock.FirewallMock.Cleanups != 1 {
			t.Errorf("expected PBR.Cleanup to invoke Firewall.Cleanup, got %d", mock.FirewallMock.Cleanups)
		}
	})

	t.Run("Apply_Errors", func(t *testing.T) {
		t.Parallel()
		mock := netstacktest.NewMockManager()
		mgr := netstack.NewPBRManager(l, mock.Network(), mock.Firewall())

		mock.NetMock.AddRuleFunc = func(_ netstack.RuleConfig) error { return errors.New("rule err") }
		if err := mgr.Apply(ctx, netstack.PBRConfig{}); err == nil {
			t.Error("expected error on AddRule failure")
		}

		mock.NetMock.AddRuleFunc = nil
		mock.NetMock.AddRouteFunc = func(_ netstack.RouteConfig) error { return errors.New("route err") }
		if err := mgr.Apply(ctx, netstack.PBRConfig{Interface: "nwg0"}); err == nil {
			t.Error("expected error on AddRoute failure")
		}

		mock.NetMock.AddRouteFunc = nil
		mock.FirewallMock.ApplyErr = errors.New("iptables err")
		if err := mgr.Apply(ctx, netstack.PBRConfig{Interface: "nwg0"}); err == nil {
			t.Error("expected error on Firewall.ApplyMangleRules failure")
		}
	})

	t.Run("MultiProfile_Tables_Apply_Status_And_Cleanup", func(t *testing.T) {
		t.Parallel()
		mock := netstacktest.NewMockManager()
		mgr := netstack.NewPBRManager(l, mock.Network(), mock.Firewall())

		if err := mgr.Apply(ctx, netstack.PBRConfig{TableID: 100, Fwmark: 0x64, Priority: 90, Interface: "awg0", IPSetName: "amnis_unlock"}); err != nil {
			t.Fatalf("Apply route 1 failed: %v", err)
		}
		if err := mgr.Apply(ctx, netstack.PBRConfig{TableID: 101, Fwmark: 0x65, Priority: 91, Interface: "awg1", IPSetName: "amnis_unlock_2"}); err != nil {
			t.Fatalf("Apply route 2 failed: %v", err)
		}

		if len(mock.NetMock.Rules) != 2 || len(mock.NetMock.Routes) != 4 {
			t.Fatalf("expected 2 rules and 4 routes across tables 100/101, got rules=%d routes=%d", len(mock.NetMock.Rules), len(mock.NetMock.Routes))
		}
		st, err := mgr.Status(ctx)
		if err != nil || !st.IsActive || st.RulesCount != 2 {
			t.Fatalf("expected active multi-profile status with 2 rules, got %+v err=%v", st, err)
		}
		if err := mgr.Cleanup(ctx); err != nil {
			t.Fatalf("Cleanup multi-profile failed: %v", err)
		}
		if len(mock.NetMock.Rules) != 0 {
			t.Errorf("expected all multi-profile rules removed on Cleanup, remaining=%+v", mock.NetMock.Rules)
		}
	})
}
