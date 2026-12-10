// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/supervisor"
	"github.com/AmnisProject/amnis/pkg/parsers"
)

type graceAwareTarget struct {
	status        supervisor.ServiceStatus
	cfg           *parsers.TransportConfig
	probeErr      error
	liveHandshake bool
	startCalls    int
	reconcileCnt  int
	failEndpoints map[string]bool
}

func (g *graceAwareTarget) ID() string                       { return "vpn-test" }
func (g *graceAwareTarget) Name() string                     { return "vpn-test" }
func (g *graceAwareTarget) Status() supervisor.ServiceStatus { return g.status }
func (g *graceAwareTarget) IsCritical() bool                 { return true }
func (g *graceAwareTarget) PreStart(context.Context) error   { return nil }
func (g *graceAwareTarget) Stop(context.Context) error {
	g.status = supervisor.StatusInactive
	return nil
}
func (g *graceAwareTarget) SetConfig(c *parsers.TransportConfig) { g.cfg = c }
func (g *graceAwareTarget) Probe(context.Context) error          { return g.probeErr }
func (g *graceAwareTarget) HasLiveHandshake() bool               { return g.liveHandshake }
func (g *graceAwareTarget) ReconcilePBR(context.Context) error {
	g.reconcileCnt++
	return nil
}

func (g *graceAwareTarget) Start(context.Context) error {
	g.startCalls++
	if g.cfg != nil && g.failEndpoints[g.cfg.Endpoint] {
		g.status = supervisor.StatusCrashed
		return errors.New("start failed")
	}
	g.status = supervisor.StatusRunning
	return nil
}

func TestFailoverController_DefaultThresholdSurvivesStartupGraceAndForwardsReconcilePBR(t *testing.T) {
	t.Parallel()

	target := &graceAwareTarget{status: supervisor.StatusRunning}
	slots := []FailoverSlot{
		{Kind: "primary_direct", Endpoint: "198.51.100.1:51820", Config: &parsers.TransportConfig{Endpoint: "198.51.100.1:51820"}},
		{Kind: "relay_fallback", Endpoint: "203.0.113.9:443", Config: &parsers.TransportConfig{Endpoint: "203.0.113.9:443"}},
	}
	// DefaultFailoverThreshold is 3; supervisor triggers Recover at 2 failures.
	fc := NewFailoverController(target, config.FailoverConfig{Enabled: true}, slots, nil)
	now := time.Unix(1700000000, 0)
	fc.nowFn = func() time.Time { return now }

	// H-10: ReconcilePBR must forward to inner without dropping the tunnel.
	if err := fc.ReconcilePBR(context.Background()); err != nil {
		t.Fatalf("ReconcilePBR failed: %v", err)
	}
	if target.reconcileCnt != 1 {
		t.Fatalf("expected ReconcilePBR forwarded once, got %d", target.reconcileCnt)
	}

	// Failure 1 & 2 -> Recover restarts Slot 0 (consecutiveFailures=2 < threshold=3).
	target.probeErr = ErrStaleHandshake
	_ = fc.Probe(context.Background())
	_ = fc.Probe(context.Background())
	if err := fc.Recover(context.Background()); err != nil {
		t.Fatalf("Recover on same slot failed: %v", err)
	}
	if fc.State().FailoverActive {
		t.Fatal("should not switch before FailThreshold=3")
	}

	// Simulate startup grace window returning nil Probe while HasLiveHandshake() is still false.
	target.probeErr = nil
	target.liveHandshake = false
	if err := fc.Probe(context.Background()); err != nil {
		t.Fatalf("grace probe failed: %v", err)
	}
	if fc.State().ConsecutiveFailures != 2 {
		t.Fatalf("grace-period nil probe must NOT clear consecutiveFailures, got %d", fc.State().ConsecutiveFailures)
	}

	// Failure 3 after grace expires -> Recover MUST switch to relay_fallback!
	target.probeErr = ErrStaleHandshake
	_ = fc.Probe(context.Background())
	if err := fc.Recover(context.Background()); err != nil {
		t.Fatalf("Recover failover switch failed: %v", err)
	}
	st := fc.State()
	if !st.FailoverActive || st.ActiveKind != "relay_fallback" {
		t.Fatalf("expected failover to relay_fallback, got %+v", st)
	}
}
