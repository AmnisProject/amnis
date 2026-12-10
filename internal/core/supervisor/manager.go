// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package supervisor

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/AmnisProject/amnis/internal/core/telemetry"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

const (
	payloadDNSBridge  = "dns-bridge"
	payloadControlAPI = "control-api"
)

// Manager orchestrates the lifecycle and drift recovery of all Amnis payloads.
type Manager struct {
	mu            sync.Mutex
	opMu          sync.Mutex
	log           *logger.Logger
	checkPBR      PBRStatusChecker
	registry      *Registry
	status        ServiceStatus
	reconciler    *Reconciler
	probeFailures map[string]int
	lastRecovery  map[string]time.Time
	nowFn         func() time.Time
	runCancel     context.CancelFunc
	wg            sync.WaitGroup
}

// NewManager initializes the central service orchestrator.
func NewManager(l *logger.Logger, checkPBR PBRStatusChecker) *Manager {
	m := &Manager{
		log:           l.WithComponent("supervisor"),
		checkPBR:      checkPBR,
		registry:      NewRegistry(),
		status:        StatusInactive,
		probeFailures: make(map[string]int),
		lastRecovery:  make(map[string]time.Time),
		nowFn:         time.Now,
	}
	m.reconciler = NewReconciler(l, m)
	return m
}

// ID returns the telemetry identifier for the supervisor.
func (m *Manager) ID() string { return "supervisor" }

// Provide populates the telemetry snapshot with service health data.
func (m *Manager) Provide(_ context.Context, s *telemetry.Snapshot) {
	m.mu.Lock()
	s.Services.GlobalStatus = m.status
	m.mu.Unlock()

	for _, p := range m.registry.All() {
		s.Services.Workers[p.ID()] = p.Status()
	}
}

// Register adds a payload to be managed by the supervisor.
func (m *Manager) Register(p Payload) {
	m.registry.Register(p)
	m.log.Info("registered service payload",
		slog.String(logger.KeyOp, logger.OpBootstrap),
		slog.String(logger.KeyService, p.ID()))
}

// Payloads returns a snapshot of all registered payloads.
func (m *Manager) Payloads() []Payload {
	return m.registry.All()
}

// Start initiates all registered payloads. If a critical payload fails, already-started
// payloads are rolled back and an error is returned.
func (m *Manager) Start(ctx context.Context) error {
	m.opMu.Lock()
	defer m.opMu.Unlock()

	start := time.Now()
	m.setStatus(StatusStarting)
	m.log.Info("supervisor initiating startup sequence",
		slog.String(logger.KeyOp, logger.OpStateChange))

	payloads := m.registry.All()
	started := make([]Payload, 0, len(payloads))

	for _, p := range payloads {
		if err := p.PreStart(ctx); err != nil {
			m.log.Error("service pre-start failed",
				slog.String(logger.KeyService, p.ID()),
				slog.Any(logger.KeyError, err))
			if p.IsCritical() {
				m.rollbackStarted(ctx, started)
				m.setStatus(StatusCrashed)
				return fmt.Errorf("supervisor: critical payload %s pre-start failed: %w", p.ID(), err)
			}
			continue
		}

		if err := p.Start(ctx); err != nil {
			m.log.Error("service start failed",
				slog.String(logger.KeyService, p.ID()),
				slog.Any(logger.KeyError, err))
			if p.IsCritical() {
				m.rollbackStarted(ctx, started)
				m.setStatus(StatusCrashed)
				return fmt.Errorf("supervisor: critical payload %s start failed: %w", p.ID(), err)
			}
			continue
		}
		started = append(started, p)
	}

	m.setStatus(StatusRunning)
	m.log.Info("supervisor sequence complete",
		slog.String(logger.KeyOp, logger.OpStateChange),
		slog.Duration(logger.KeyTook, time.Since(start)))

	runCtx, cancel := context.WithCancel(ctx)
	m.mu.Lock()
	if m.runCancel != nil {
		m.runCancel()
	}
	m.runCancel = cancel
	m.mu.Unlock()

	m.wg.Add(2)
	go func() {
		defer m.wg.Done()
		m.runProber(runCtx)
	}()
	go func() {
		defer m.wg.Done()
		m.reconciler.Run(runCtx)
	}()
	return nil
}

func (m *Manager) rollbackStarted(ctx context.Context, started []Payload) {
	for i := len(started) - 1; i >= 0; i-- {
		_ = started[i].Stop(ctx)
	}
}

// Stop gracefully shuts down background loops and all payloads in reverse registration order.
func (m *Manager) Stop(ctx context.Context) error {
	m.mu.Lock()
	cancel := m.runCancel
	m.runCancel = nil
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	m.wg.Wait()

	m.opMu.Lock()
	defer m.opMu.Unlock()

	start := time.Now()
	m.log.Warn("supervisor initiating shutdown sequence",
		slog.String(logger.KeyOp, logger.OpStateChange))

	payloads := m.registry.All()
	for i := len(payloads) - 1; i >= 0; i-- {
		p := payloads[i]
		if err := p.Stop(ctx); err != nil {
			m.log.Error("service stop warning",
				slog.String(logger.KeyService, p.ID()),
				slog.Any(logger.KeyError, err))
		}
	}

	m.setStatus(StatusInactive)
	m.log.Info("supervisor shutdown complete",
		slog.String(logger.KeyOp, logger.OpStateChange),
		slog.Duration(logger.KeyTook, time.Since(start)))
	return nil
}

// handleDrift attempts in-place PBR reconciliation without duplicating listener or tunnel processes.
func (m *Manager) handleDrift(ctx context.Context, component string) {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	if ctx.Err() != nil {
		return
	}
	m.setStatus(StatusDegraded)

	m.log.Warn("handling kernel state drift",
		slog.String(logger.KeyOp, logger.OpReconcile),
		slog.String("component", component))

	recovered := true
	for _, p := range m.registry.All() {
		if p.ID() == payloadDNSBridge || p.ID() == payloadControlAPI {
			continue
		}
		if rec, ok := p.(PBRRecoverer); ok {
			if err := rec.ReconcilePBR(ctx); err != nil {
				m.log.Error("in-place PBR reconciliation failed",
					slog.String(logger.KeyService, p.ID()),
					slog.Any(logger.KeyError, err))
				recovered = false
			}
			continue
		}
		_ = p.Stop(ctx)
		if err := p.Start(ctx); err != nil {
			m.log.Error("failed to restart payload after drift",
				slog.String(logger.KeyService, p.ID()),
				slog.Any(logger.KeyError, err))
			recovered = false
		}
	}

	if recovered {
		m.maybeRestoreRunning()
	}
}

// Status returns the current global status of the supervisor.
func (m *Manager) Status() ServiceStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status
}

func (m *Manager) setStatus(s ServiceStatus) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.status = s
}
