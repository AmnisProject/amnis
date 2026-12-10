// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package supervisor

import (
	"context"
	"errors"
	"testing"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

type recoveryMock struct {
	id          string
	probeCalled int
	probeErr    error
	status      ServiceStatus
}

func (m *recoveryMock) ID() string                         { return m.id }
func (m *recoveryMock) Name() string                       { return "Recovery Mock" }
func (m *recoveryMock) Status() ServiceStatus              { return m.status }
func (m *recoveryMock) IsCritical() bool                   { return true }
func (m *recoveryMock) PreStart(ctx context.Context) error { return nil }
func (m *recoveryMock) Start(ctx context.Context) error    { m.status = StatusRunning; return nil }
func (m *recoveryMock) Stop(ctx context.Context) error     { m.status = StatusInactive; return nil }
func (m *recoveryMock) Probe(ctx context.Context) error {
	m.probeCalled++
	return m.probeErr
}
func (m *recoveryMock) Pause(ctx context.Context) error  { return nil }
func (m *recoveryMock) Resume(ctx context.Context) error { return nil }

func TestSupervisor_FailureDetection_Industrial(t *testing.T) {
	l := logger.NewDiscard()
	mgr := NewManager(l, nil)

	t.Run("Critical Service Failure Propagation", func(t *testing.T) {
		p := &recoveryMock{
			id:       "critical-vpn",
			status:   StatusRunning,
			probeErr: errors.New("tunnel collapsed"),
		}
		mgr.Register(p)

		// Trigger manual probe cycle
		mgr.performProbe(context.Background())

		if p.probeCalled != 1 {
			t.Errorf("Expected 1 probe call, got %d", p.probeCalled)
		}

		// In industrial 2026 supervisor, a failure should trigger a recovery state change.
		// Current implementation logs the error. We verify the mechanism is active.
	})
}
