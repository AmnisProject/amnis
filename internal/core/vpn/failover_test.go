// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/supervisor"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/pkg/parsers"
)

type fakeFailoverTarget struct {
	mu          sync.Mutex
	cfg         *parsers.TransportConfig
	status      supervisor.ServiceStatus
	probeErr    error
	startErr    error
	startEvents []string
}

func (f *fakeFailoverTarget) ID() string                       { return "default" }
func (f *fakeFailoverTarget) Name() string                     { return "Fake VPN" }
func (f *fakeFailoverTarget) Status() supervisor.ServiceStatus { return f.status }
func (f *fakeFailoverTarget) IsCritical() bool                 { return true }
func (f *fakeFailoverTarget) PreStart(_ context.Context) error { return nil }
func (f *fakeFailoverTarget) Stop(_ context.Context) error {
	f.status = supervisor.StatusInactive
	return nil
}

func (f *fakeFailoverTarget) SetConfig(c *parsers.TransportConfig) {
	f.mu.Lock()
	f.cfg = c
	f.mu.Unlock()
}

func (f *fakeFailoverTarget) Start(_ context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.startErr != nil {
		return f.startErr
	}
	f.status = supervisor.StatusRunning
	if f.cfg != nil {
		f.startEvents = append(f.startEvents, f.cfg.Endpoint)
	}
	return nil
}

func (f *fakeFailoverTarget) Probe(_ context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.probeErr
}

func TestBuildFailoverSlotsBothMode(t *testing.T) {
	t.Parallel()

	primary := &parsers.TransportConfig{Name: "main", Endpoint: "198.51.100.1:51820"}
	backup := &parsers.TransportConfig{Name: "backup", Endpoint: "203.0.113.2:51820"}
	conn := config.ActiveConnection{
		ID:      "default",
		Profile: "main.conf",
		Relay:   &config.RelayConfig{Enabled: false, Host: "198.51.100.99", Port: 443},
		Failover: &config.FailoverConfig{
			Enabled:       true,
			Mode:          config.FailoverModeBoth,
			BackupProfile: "backup.conf",
		},
	}

	slots := BuildFailoverSlots(&conn, primary, backup)
	if len(slots) != 3 {
		t.Fatalf("expected 3 slots, got %d: %+v", len(slots), slots)
	}
	if slots[0].Kind != "primary_direct" || slots[0].Endpoint != "198.51.100.1:51820" {
		t.Errorf("slot[0] = %+v", slots[0])
	}
	if slots[1].Kind != "relay_fallback" || slots[1].Endpoint != "198.51.100.99:443" {
		t.Errorf("slot[1] = %+v", slots[1])
	}
	if slots[2].Kind != "backup_profile" || slots[2].Endpoint != "203.0.113.2:51820" {
		t.Errorf("slot[2] = %+v", slots[2])
	}
}

func TestFailoverControllerSwitchCooldownAndAutoFailback(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	target := &fakeFailoverTarget{}
	slots := []FailoverSlot{
		{Kind: "primary_direct", Profile: "main.conf", Endpoint: "198.51.100.1:51820", Config: &parsers.TransportConfig{Endpoint: "198.51.100.1:51820"}},
		{Kind: "relay_fallback", Profile: "main.conf", Endpoint: "198.51.100.99:443", Config: &parsers.TransportConfig{Endpoint: "198.51.100.99:443"}},
		{Kind: "backup_profile", Profile: "backup.conf", Endpoint: "203.0.113.2:51820", Config: &parsers.TransportConfig{Endpoint: "203.0.113.2:51820"}},
	}
	foCfg := config.FailoverConfig{
		Enabled:             true,
		Mode:                config.FailoverModeBoth,
		BackupProfile:       "backup.conf",
		FailThreshold:       2,
		CooldownSec:         120,
		AutoFailback:        true,
		FailbackIntervalSec: 300,
	}

	ctrl := NewFailoverController(target, foCfg, slots, logger.NewDiscard())
	ctrl.nowFn = func() time.Time { return now }

	ctx := context.Background()
	if err := ctrl.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}

	// 1st failure: below threshold -> Recover restarts primary without switching.
	target.probeErr = ErrStaleHandshake
	_ = ctrl.Probe(ctx)
	if err := ctrl.Recover(ctx); err != nil {
		t.Fatalf("Recover(1): %v", err)
	}
	if st := ctrl.State(); st.FailoverActive || st.ActiveKind != "primary_direct" {
		t.Fatalf("expected no switch yet, got %+v", st)
	}

	// 2nd consecutive failure: meets threshold -> switches to relay_fallback.
	_ = ctrl.Probe(ctx)
	if err := ctrl.Recover(ctx); err != nil {
		t.Fatalf("Recover(2): %v", err)
	}
	if st := ctrl.State(); !st.FailoverActive || st.ActiveKind != "relay_fallback" || st.SwitchCount != 1 {
		t.Fatalf("expected switch to relay_fallback, got %+v", st)
	}

	// Cooldown active (only 30s elapsed): even 2 more failures must NOT flap to backup yet.
	now = now.Add(30 * time.Second)
	_ = ctrl.Probe(ctx)
	_ = ctrl.Probe(ctx)
	if err := ctrl.Recover(ctx); err != nil {
		t.Fatalf("Recover during cooldown: %v", err)
	}
	if st := ctrl.State(); st.ActiveKind != "relay_fallback" || st.SwitchCount != 1 {
		t.Fatalf("cooldown violated, got %+v", st)
	}

	// After cooldown elapses -> switches to backup_profile.
	now = now.Add(100 * time.Second)
	if err := ctrl.Recover(ctx); err != nil {
		t.Fatalf("Recover after cooldown: %v", err)
	}
	if st := ctrl.State(); st.ActiveKind != "backup_profile" || st.SwitchCount != 2 {
		t.Fatalf("expected backup_profile after cooldown, got %+v", st)
	}

	// Tunnel becomes healthy on backup; after failback interval, Probe triggers auto-failback to primary.
	target.probeErr = nil
	now = now.Add(301 * time.Second)
	if err := ctrl.Probe(ctx); err != nil {
		t.Fatalf("healthy Probe: %v", err)
	}
	if st := ctrl.State(); st.FailoverActive || st.ActiveKind != "primary_direct" || st.SwitchCount != 3 {
		t.Fatalf("expected auto-failback to primary_direct, got %+v", st)
	}

	// Ensure start failure during switch preserves previous slot.
	target.probeErr = errors.New("dead")
	now = now.Add(200 * time.Second)
	_ = ctrl.Probe(ctx)
	_ = ctrl.Probe(ctx)
	target.startErr = errors.New("uapi failure")
	if err := ctrl.Recover(ctx); err == nil {
		t.Fatal("expected Recover error when target.Start fails")
	}
	if st := ctrl.State(); st.ActiveKind != "primary_direct" {
		t.Fatalf("expected slot preserved on failed switch, got %+v", st)
	}
}

type fakeHandshakeTarget struct {
	fakeFailoverTarget
	liveByEndpoint map[string]bool
}

func (f *fakeHandshakeTarget) HasLiveHandshake() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cfg == nil {
		return false
	}
	return f.liveByEndpoint[f.cfg.Endpoint]
}

func TestFailoverController_FailbackRevertsWhenPrimaryDead_A1(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	target := &fakeHandshakeTarget{
		liveByEndpoint: map[string]bool{
			"198.51.100.1:443": false, // primary dead
			"203.0.113.2:443":  true,  // backup healthy
		},
	}
	slots := []FailoverSlot{
		{Kind: "primary_direct", Profile: "main.conf", Endpoint: "198.51.100.1:443", Config: &parsers.TransportConfig{Endpoint: "198.51.100.1:443"}},
		{Kind: "backup_profile", Profile: "backup.conf", Endpoint: "203.0.113.2:443", Config: &parsers.TransportConfig{Endpoint: "203.0.113.2:443"}},
	}
	foCfg := config.FailoverConfig{
		Enabled:             true,
		Mode:                config.FailoverModeBoth,
		BackupProfile:       "backup.conf",
		FailThreshold:       1,
		CooldownSec:         60,
		AutoFailback:        true,
		FailbackIntervalSec: 300,
	}

	ctrl := NewFailoverController(target, foCfg, slots, logger.NewDiscard())
	ctrl.nowFn = func() time.Time { return now }
	ctrl.failbackVerifyTimeout = 15 * time.Millisecond
	ctrl.failbackPollInterval = 5 * time.Millisecond

	ctx := context.Background()
	_ = ctrl.Start(ctx)
	target.probeErr = ErrStaleHandshake
	_ = ctrl.Probe(ctx)
	if err := ctrl.Recover(ctx); err != nil {
		t.Fatalf("Recover to backup: %v", err)
	}
	if st := ctrl.State(); st.ActiveKind != "backup_profile" {
		t.Fatalf("expected backup_profile, got %+v", st)
	}

	// Backup is healthy; failback interval elapses, primary STILL has no handshake -> MUST revert to backup.
	target.probeErr = nil
	now = now.Add(301 * time.Second)
	if err := ctrl.Probe(ctx); err != nil {
		t.Fatalf("Probe on backup: %v", err)
	}
	if st := ctrl.State(); st.ActiveKind != "backup_profile" || !st.FailoverActive {
		t.Fatalf("expected failback to revert to backup_profile when primary has no handshake, got %+v", st)
	}

	// Now primary recovers -> next failback window switches back to primary_direct.
	target.mu.Lock()
	target.liveByEndpoint["198.51.100.1:443"] = true
	target.mu.Unlock()
	now = now.Add(301 * time.Second)
	if err := ctrl.Probe(ctx); err != nil {
		t.Fatalf("Probe after primary recovery: %v", err)
	}
	if st := ctrl.State(); st.ActiveKind != "primary_direct" || st.FailoverActive {
		t.Fatalf("expected failback to primary_direct once handshake is live, got %+v", st)
	}
}
