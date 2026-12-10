// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package supervisor

import (
	"context"
	"log/slog"
	"time"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

// Reconciler periodically checks kernel PBR state and recovers from NDM rule flushes.
type Reconciler struct {
	log      *logger.Logger
	mgr      *Manager
	interval time.Duration
}

// NewReconciler initializes a new reconciliation engine.
func NewReconciler(l *logger.Logger, mgr *Manager) *Reconciler {
	return &Reconciler{
		log:      l.WithComponent("reconciler"),
		mgr:      mgr,
		interval: 45 * time.Second,
	}
}

// Run starts the reconciliation loop until ctx is cancelled.
func (r *Reconciler) Run(ctx context.Context) {
	r.log.Info("reconciler loop initiated",
		slog.String(logger.KeyOp, logger.OpBootstrap),
		slog.Duration("interval", r.interval))

	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			r.reconcile(ctx)
		case <-ctx.Done():
			r.log.Info("reconciler loop terminated")
			return
		}
	}
}

// reconcile detects missing PBR rules and triggers recovery, including when StatusDegraded.
func (r *Reconciler) reconcile(ctx context.Context) {
	defer func() {
		if rec := recover(); rec != nil {
			r.log.Error("panic recovered in reconciler", slog.Any(logger.KeyError, rec))
		}
	}()
	status := r.mgr.Status()
	if status != StatusRunning && status != StatusDegraded {
		return
	}
	if r.mgr.checkPBR == nil {
		return
	}

	r.log.Debug("starting reconciliation pass", slog.String(logger.KeyOp, logger.OpReconcile))

	active, err := r.mgr.checkPBR(ctx)
	if err != nil {
		r.log.Error("failed to check PBR status", slog.Any(logger.KeyError, err))
		r.mgr.setStatus(StatusDegraded)
		return
	}

	if !active {
		r.log.Warn("PBR drift detected: rules missing from kernel, triggering recovery",
			slog.String(logger.KeyOp, logger.OpReconcile))
		r.mgr.handleDrift(ctx, "pbr")
		return
	}

	if status == StatusDegraded {
		r.mgr.maybeRestoreRunning()
	}
}
