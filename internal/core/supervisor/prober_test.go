// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package supervisor

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

type proberMock struct {
	id          string
	status      ServiceStatus
	probeCalled int
	probeErr    error
}

func (m *proberMock) ID() string                         { return m.id }
func (m *proberMock) Name() string                       { return "Prober Mock" }
func (m *proberMock) Status() ServiceStatus              { return m.status }
func (m *proberMock) IsCritical() bool                   { return true }
func (m *proberMock) PreStart(ctx context.Context) error { return nil }
func (m *proberMock) Start(ctx context.Context) error    { return nil }
func (m *proberMock) Stop(ctx context.Context) error     { return nil }
func (m *proberMock) Probe(ctx context.Context) error {
	m.probeCalled++
	return m.probeErr
}
func (m *proberMock) Pause(ctx context.Context) error  { return nil }
func (m *proberMock) Resume(ctx context.Context) error { return nil }

type selfHealingMock struct {
	proberMock
	recoverCalled int
	recoverErr    error
}

func (m *selfHealingMock) Recover(_ context.Context) error {
	m.recoverCalled++
	return m.recoverErr
}

func TestProber_StandardCycle(t *testing.T) {
	t.Parallel()
	l := logger.NewDiscard()
	mgr := NewManager(l, nil)

	healthy := &proberMock{id: "healthy", status: StatusRunning}
	failing := &proberMock{id: "failing", status: StatusRunning, probeErr: errors.New("link down")}
	starting := &proberMock{id: "starting", status: StatusStarting}

	mgr.Register(healthy)
	mgr.Register(failing)
	mgr.Register(starting)

	mgr.performProbe(context.Background())

	if healthy.probeCalled != 1 {
		t.Errorf("Healthy service expected 1 probe, got %d", healthy.probeCalled)
	}
	if failing.probeCalled != 1 {
		t.Errorf("Failing service expected 1 probe, got %d", failing.probeCalled)
	}
	if starting.probeCalled != 0 {
		t.Errorf("Starting service should not be probed, but got %d calls", starting.probeCalled)
	}
}

func TestProber_SelfHealingThresholdAndCooldown(t *testing.T) {
	t.Parallel()
	l := logger.NewDiscard()
	mgr := NewManager(l, nil)

	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	mgr.nowFn = func() time.Time { return now }
	mgr.setStatus(StatusRunning)

	svc := &selfHealingMock{
		proberMock: proberMock{
			id:       "awg0",
			status:   StatusRunning,
			probeErr: errors.New("stale handshake"),
		},
	}
	mgr.Register(svc)

	// First failure marks Degraded but does not trigger recovery yet (flap guard).
	mgr.performProbe(context.Background())
	if svc.recoverCalled != 0 {
		t.Fatalf("expected 0 recoveries on first failure, got %d", svc.recoverCalled)
	}
	if mgr.Status() != StatusDegraded {
		t.Fatalf("expected StatusDegraded after probe failure, got %v", mgr.Status())
	}

	// Second consecutive failure reaches threshold -> triggers Recover and restores StatusRunning.
	mgr.performProbe(context.Background())
	if svc.recoverCalled != 1 {
		t.Fatalf("expected 1 recovery after 2 failures, got %d", svc.recoverCalled)
	}
	if mgr.Status() != StatusRunning {
		t.Fatalf("expected StatusRunning after successful recovery, got %v", mgr.Status())
	}

	// Two more failures within cooldown window must NOT trigger another restart.
	now = now.Add(30 * time.Second)
	mgr.performProbe(context.Background())
	mgr.performProbe(context.Background())
	if svc.recoverCalled != 1 {
		t.Fatalf("expected cooldown to suppress recovery, got %d recoveries", svc.recoverCalled)
	}

	// Once cooldown elapses, the next failing probe triggers recovery again.
	now = now.Add(recoveryCooldown)
	mgr.performProbe(context.Background())
	if svc.recoverCalled != 2 {
		t.Fatalf("expected recovery after cooldown elapsed, got %d", svc.recoverCalled)
	}
}

func TestProber_TransientFailureResetsCounter(t *testing.T) {
	t.Parallel()
	l := logger.NewDiscard()
	mgr := NewManager(l, nil)
	mgr.setStatus(StatusRunning)

	svc := &selfHealingMock{
		proberMock: proberMock{
			id:       "awg0",
			status:   StatusRunning,
			probeErr: errors.New("transient error"),
		},
	}
	mgr.Register(svc)

	mgr.performProbe(context.Background())
	svc.probeErr = nil
	mgr.performProbe(context.Background())
	if mgr.Status() != StatusRunning {
		t.Fatalf("expected StatusRunning after recovery probe, got %v", mgr.Status())
	}

	// Another single failure should still not trigger recovery because counter was reset.
	svc.probeErr = errors.New("transient error 2")
	mgr.performProbe(context.Background())
	if svc.recoverCalled != 0 {
		t.Fatalf("expected 0 recoveries after reset, got %d", svc.recoverCalled)
	}
}
