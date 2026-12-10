// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package supervisor

import (
	"context"
	"errors"
	"testing"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

type simpleMock struct {
	id         string
	status     ServiceStatus
	critical   bool
	startErr   error
	reconciled int
	stopped    int
	started    int
}

func (m *simpleMock) ID() string                     { return m.id }
func (m *simpleMock) Name() string                   { return "Simple Mock" }
func (m *simpleMock) Status() ServiceStatus          { return m.status }
func (m *simpleMock) IsCritical() bool               { return m.critical }
func (m *simpleMock) PreStart(context.Context) error { return nil }
func (m *simpleMock) Probe(context.Context) error    { return nil }
func (m *simpleMock) Start(context.Context) error {
	m.started++
	if m.startErr != nil {
		m.status = StatusCrashed
		return m.startErr
	}
	m.status = StatusRunning
	return nil
}

func (m *simpleMock) Stop(context.Context) error {
	m.stopped++
	m.status = StatusInactive
	return nil
}

type recoverableMock struct {
	simpleMock
}

func (r *recoverableMock) ReconcilePBR(context.Context) error {
	r.reconciled++
	return nil
}

func TestManager_Orchestration_Industrial(t *testing.T) {
	l := logger.NewDiscard()
	mgr := NewManager(l, func(context.Context) (bool, error) { return true, nil })

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	p1 := &simpleMock{id: "payload-1", status: StatusInactive, critical: true}
	mgr.Register(p1)

	if err := mgr.Start(ctx); err != nil {
		t.Fatalf("Supervisor failed to start: %v", err)
	}
	if p1.Status() != StatusRunning || mgr.Status() != StatusRunning {
		t.Errorf("expected Running, got payload=%s mgr=%s", p1.Status(), mgr.Status())
	}

	_ = mgr.Stop(context.Background())
	if p1.Status() != StatusInactive || mgr.Status() != StatusInactive {
		t.Errorf("expected Inactive after Stop, got payload=%s mgr=%s", p1.Status(), mgr.Status())
	}
}

func TestManager_CriticalStartFailureRollsBack(t *testing.T) {
	l := logger.NewDiscard()
	mgr := NewManager(l, nil)

	p1 := &simpleMock{id: "first", status: StatusInactive, critical: true}
	p2 := &simpleMock{id: "second", status: StatusInactive, critical: true, startErr: errors.New("boom")}
	mgr.Register(p1)
	mgr.Register(p2)

	if err := mgr.Start(context.Background()); err == nil {
		t.Fatal("expected Start error when critical payload fails")
	}
	if p1.stopped != 1 {
		t.Errorf("expected first payload to be rolled back on critical failure, stopped=%d", p1.stopped)
	}
	if mgr.Status() != StatusCrashed {
		t.Errorf("expected manager StatusCrashed, got %s", mgr.Status())
	}
}

func TestManagerDriftRecovery_PrefersInPlacePBRReconcile(t *testing.T) {
	l := logger.NewDiscard()
	mgr := NewManager(l, nil)

	vpnPayload := &recoverableMock{simpleMock: simpleMock{id: "vpn-tunnel-1", status: StatusRunning}}
	dnsPayload := &simpleMock{id: payloadDNSBridge, status: StatusRunning}
	mgr.Register(vpnPayload)
	mgr.Register(dnsPayload)

	mgr.handleDrift(context.Background(), "pbr")

	if vpnPayload.reconciled != 1 {
		t.Fatalf("expected ReconcilePBR called once, got %d", vpnPayload.reconciled)
	}
	if vpnPayload.started != 0 {
		t.Fatalf("expected Start NOT called for PBRRecoverer payload, got %d", vpnPayload.started)
	}
	if dnsPayload.started != 0 || dnsPayload.stopped != 0 {
		t.Fatalf("expected dns-bridge untouched during drift recovery")
	}
	if mgr.Status() != StatusRunning {
		t.Fatalf("expected StatusRunning after recovery, got %s", mgr.Status())
	}
}

func TestReconciler_RecoversFromDegradedState(t *testing.T) {
	l := logger.NewDiscard()
	active := false
	mgr := NewManager(l, func(context.Context) (bool, error) { return active, nil })
	vpnPayload := &recoverableMock{simpleMock: simpleMock{id: "vpn-1", status: StatusRunning}}
	mgr.Register(vpnPayload)
	mgr.setStatus(StatusDegraded)

	mgr.reconciler.reconcile(context.Background())
	if vpnPayload.reconciled != 1 || mgr.Status() != StatusRunning {
		t.Fatalf("expected reconciler to recover from StatusDegraded, reconciled=%d status=%s", vpnPayload.reconciled, mgr.Status())
	}
}
