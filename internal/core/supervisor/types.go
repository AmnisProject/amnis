// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package supervisor

import (
	"context"

	"github.com/AmnisProject/amnis/internal/core/telemetry"
)

// ServiceStatus aliases telemetry.ServiceStatus for lifecycle observability.
type ServiceStatus = telemetry.ServiceStatus

const (
	// StatusInactive indicates the service is initialized but not running.
	StatusInactive = telemetry.StatusInactive
	// StatusStarting indicates the service is currently starting up.
	StatusStarting = telemetry.StatusStarting
	// StatusRunning indicates the service is fully operational.
	StatusRunning = telemetry.StatusRunning
	// StatusDegraded indicates the service is running with degraded state.
	StatusDegraded = telemetry.StatusDegraded
	// StatusCrashed indicates the service encountered a fatal error.
	StatusCrashed = telemetry.StatusCrashed
	// StatusRestarting indicates the supervisor is recovering the service.
	StatusRestarting = telemetry.StatusRestarting
	// StatusPaused indicates traffic interception is suspended.
	StatusPaused = telemetry.StatusPaused
)

// PBRStatusChecker reports whether kernel PBR rules are currently active.
type PBRStatusChecker func(ctx context.Context) (active bool, err error)

// Payload defines the lifecycle contract for a managed Amnis component.
type Payload interface {
	ID() string
	Name() string
	Status() ServiceStatus
	IsCritical() bool

	PreStart(ctx context.Context) error
	Start(ctx context.Context) error
	Stop(ctx context.Context) error
	Probe(ctx context.Context) error
}

// PBRRecoverer is an optional interface implemented by payloads that can
// re-apply kernel PBR rules in place without restarting their transport daemon.
type PBRRecoverer interface {
	ReconcilePBR(ctx context.Context) error
}

// SelfHealer is an optional interface implemented by payloads that support
// targeted in-place recovery (e.g. restarting a stalled userspace tunnel)
// after consecutive health probe failures.
type SelfHealer interface {
	Recover(ctx context.Context) error
}
