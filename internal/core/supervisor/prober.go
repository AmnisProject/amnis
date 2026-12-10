// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package supervisor

import (
	"context"
	"log/slog"
	"time"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

const (
	defaultProbeInterval   = 30 * time.Second
	probeRecoveryThreshold = 2
	recoveryCooldown       = 2 * time.Minute
)

func (m *Manager) runProber(ctx context.Context) {
	m.log.Info("background health monitoring started",
		slog.String(logger.KeyOp, logger.OpBootstrap))

	ticker := time.NewTicker(defaultProbeInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			m.performProbe(ctx)
		case <-ctx.Done():
			return
		}
	}
}

func (m *Manager) performProbe(ctx context.Context) {
	defer func() {
		if rec := recover(); rec != nil {
			m.log.Error("panic recovered in health prober", slog.Any(logger.KeyError, rec))
		}
	}()
	for _, p := range m.registry.All() {
		st := p.Status()
		if st != StatusRunning && st != StatusDegraded && st != StatusCrashed {
			continue
		}

		start := time.Now()
		err := p.Probe(ctx)
		took := time.Since(start)

		if err != nil {
			failures := m.recordProbeFailure(p.ID())
			m.log.Error("service health check failed",
				slog.String(logger.KeyOp, logger.OpHealthCheck),
				slog.String(logger.KeyService, p.ID()),
				slog.Int(logger.KeyRetry, failures),
				slog.Duration(logger.KeyTook, took),
				slog.Any(logger.KeyError, err))
			if p.IsCritical() {
				m.setStatus(StatusDegraded)
			}
			if healer, ok := p.(SelfHealer); ok && failures >= probeRecoveryThreshold {
				m.trySelfHeal(ctx, p, healer, failures, err)
			}
			continue
		}

		if m.resetProbeFailure(p.ID()) {
			m.log.Info("service health check recovered",
				slog.String(logger.KeyOp, logger.OpHealthCheck),
				slog.String(logger.KeyService, p.ID()))
			m.maybeRestoreRunning()
		}

		m.log.Debug("service is healthy",
			slog.String(logger.KeyOp, logger.OpHealthCheck),
			slog.String(logger.KeyService, p.ID()),
			slog.Duration(logger.KeyTook, took))
	}
}

func (m *Manager) trySelfHeal(ctx context.Context, p Payload, healer SelfHealer, failures int, probeErr error) {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	if m.Status() == StatusInactive {
		return
	}
	now := m.now()
	m.mu.Lock()
	if last, ok := m.lastRecovery[p.ID()]; ok && now.Sub(last) < recoveryCooldown {
		m.mu.Unlock()
		return
	}
	m.lastRecovery[p.ID()] = now
	m.mu.Unlock()

	m.log.Warn("triggering self-healing recovery",
		slog.String(logger.KeyOp, logger.OpReconcile),
		slog.String(logger.KeyService, p.ID()),
		slog.Int(logger.KeyRetry, failures),
		slog.String(logger.KeyReason, probeErr.Error()))

	start := time.Now()
	if err := healer.Recover(ctx); err != nil {
		m.log.Error("self-healing recovery failed",
			slog.String(logger.KeyOp, logger.OpReconcile),
			slog.String(logger.KeyService, p.ID()),
			slog.Duration(logger.KeyTook, time.Since(start)),
			slog.Any(logger.KeyError, err))
		return
	}

	m.resetProbeFailure(p.ID())
	m.log.Info("self-healing recovery succeeded",
		slog.String(logger.KeyOp, logger.OpReconcile),
		slog.String(logger.KeyService, p.ID()),
		slog.Duration(logger.KeyTook, time.Since(start)))
	m.maybeRestoreRunning()
}

func (m *Manager) recordProbeFailure(id string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.probeFailures[id]++
	return m.probeFailures[id]
}

func (m *Manager) resetProbeFailure(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	had := m.probeFailures[id] > 0
	m.probeFailures[id] = 0
	return had
}

func (m *Manager) maybeRestoreRunning() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.status != StatusDegraded {
		return
	}
	for _, p := range m.registry.All() {
		if p.IsCritical() && m.probeFailures[p.ID()] > 0 {
			return
		}
	}
	m.status = StatusRunning
}

func (m *Manager) now() time.Time {
	if m.nowFn != nil {
		return m.nowFn()
	}
	return time.Now()
}
