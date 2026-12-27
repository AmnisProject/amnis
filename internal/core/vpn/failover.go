// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/supervisor"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/pkg/parsers"
)

// FailoverTarget is any VPN provisioner capable of hot-swapping its transport config and restarting.
type FailoverTarget interface {
	supervisor.Payload
	SetConfig(cfg *parsers.TransportConfig)
}

type handshakeReporter interface {
	HasLiveHandshake() bool
}

var (
	_ FailoverTarget          = (*UserspaceProvisioner)(nil)
	_ supervisor.SelfHealer   = (*FailoverController)(nil)
	_ supervisor.PBRRecoverer = (*FailoverController)(nil)
)

// FailoverController wraps a VPN FailoverTarget with anti-flap multi-path failover and optional auto-failback.
type FailoverController struct {
	mu                  sync.RWMutex
	opMu                sync.Mutex
	inner               FailoverTarget
	cfg                 config.FailoverConfig
	slots               []FailoverSlot
	activeIdx           int
	consecutiveFailures int
	sameSlotRestarted   bool
	switchCount         int
	lastSwitchAt        time.Time
	lastReason          string
	log                 *logger.Logger
	nowFn               func() time.Time
}

// NewFailoverController wraps inner with the ordered candidate slots and failover policy.
func NewFailoverController(inner FailoverTarget, cfg config.FailoverConfig, slots []FailoverSlot, l *logger.Logger) *FailoverController {
	if l == nil {
		l = logger.NewDiscard()
	}
	return &FailoverController{
		inner: inner,
		cfg:   cfg,
		slots: slots,
		log:   l.WithComponent("vpn-failover"),
		nowFn: time.Now,
	}
}

// ID returns the underlying VPN payload identifier.
func (c *FailoverController) ID() string { return c.inner.ID() }

// KernelInterface returns the active Linux netdev name if the wrapped provisioner exposes it.
func (c *FailoverController) KernelInterface() string {
	type ifaceProvider interface{ KernelInterface() string }
	if kp, ok := c.inner.(ifaceProvider); ok {
		return kp.KernelInterface()
	}
	return ""
}

// Name returns the underlying VPN payload display name.
func (c *FailoverController) Name() string { return c.inner.Name() }

// Status returns the current lifecycle state of the wrapped VPN payload.
func (c *FailoverController) Status() supervisor.ServiceStatus { return c.inner.Status() }

// IsCritical returns whether the wrapped VPN payload is critical to the supervisor.
func (c *FailoverController) IsCritical() bool { return c.inner.IsCritical() }

// PreStart delegates pre-flight checks to the wrapped VPN payload.
func (c *FailoverController) PreStart(ctx context.Context) error {
	return c.inner.PreStart(ctx)
}

// Start applies the active slot transport configuration and starts the wrapped VPN payload.
func (c *FailoverController) Start(ctx context.Context) error {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	c.mu.RLock()
	var slotCfg *parsers.TransportConfig
	if len(c.slots) > 0 {
		slotCfg = c.slots[c.activeIdx].Config
	}
	c.mu.RUnlock()
	if slotCfg != nil {
		c.inner.SetConfig(slotCfg)
	}
	return c.inner.Start(ctx)
}

// Stop terminates the wrapped VPN payload cleanly.
func (c *FailoverController) Stop(ctx context.Context) error {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	return c.inner.Stop(ctx)
}

// ReconcilePBR forwards in-place PBR reconciliation to the wrapped provisioner without dropping the tunnel.
func (c *FailoverController) ReconcilePBR(ctx context.Context) error {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	if rec, ok := c.inner.(supervisor.PBRRecoverer); ok {
		return rec.ReconcilePBR(ctx)
	}
	return nil
}

// Probe forwards health checks to the active tunnel, tracks consecutive failures,
// and triggers automatic failback to Slot 0 when AutoFailback is enabled.
func (c *FailoverController) Probe(ctx context.Context) error {
	err := c.inner.Probe(ctx)
	if err != nil {
		c.mu.Lock()
		c.consecutiveFailures++
		c.lastReason = err.Error()
		c.mu.Unlock()
		return err
	}

	c.mu.Lock()
	graceOnly := false
	if hr, ok := c.inner.(handshakeReporter); ok && c.sameSlotRestarted && !hr.HasLiveHandshake() {
		graceOnly = true
	}
	if !graceOnly {
		c.consecutiveFailures = 0
		c.sameSlotRestarted = false
	}
	shouldFailback := !graceOnly && c.cfg.Enabled && c.cfg.AutoFailback &&
		c.activeIdx != 0 && len(c.slots) > 1 &&
		!c.lastSwitchAt.IsZero() && c.now().Sub(c.lastSwitchAt) >= c.cfg.EffectiveFailbackInterval()
	c.mu.Unlock()

	if shouldFailback {
		c.tryFailback(ctx)
	}
	return nil
}

// Recover restarts the active tunnel or fails over to the next candidate slot once
// FailThreshold is met and the anti-flap cooldown has elapsed.
func (c *FailoverController) Recover(ctx context.Context) error {
	c.opMu.Lock()
	defer c.opMu.Unlock()

	c.mu.Lock()
	now := c.now()
	canSwitch := c.cfg.Enabled && len(c.slots) > 1 &&
		c.consecutiveFailures >= c.cfg.EffectiveThreshold() &&
		(c.lastSwitchAt.IsZero() || now.Sub(c.lastSwitchAt) >= c.cfg.EffectiveCooldown())
	if !canSwitch {
		c.sameSlotRestarted = true
		c.mu.Unlock()
		return c.inner.Start(ctx)
	}
	prevIdx := c.activeIdx
	slots := append([]FailoverSlot(nil), c.slots...)
	reason := c.lastReason
	c.mu.Unlock()

	var lastErr error
	for step := 1; step < len(slots); step++ {
		nextIdx := (prevIdx + step) % len(slots)
		next := slots[nextIdx]
		c.log.Warn("switching VPN tunnel to failover candidate",
			slog.String(logger.KeyOp, "failover"),
			slog.String(logger.KeyService, c.ID()),
			slog.String("slot", next.Kind),
			slog.String(logger.KeyEndpoint, next.Endpoint),
			slog.String(logger.KeyReason, reason))

		c.inner.SetConfig(next.Config)
		if err := c.inner.Start(ctx); err != nil {
			lastErr = fmt.Errorf("vpn-failover: switch to %s (%s) failed: %w", next.Kind, next.Endpoint, err)
			continue
		}
		c.mu.Lock()
		c.activeIdx = nextIdx
		c.switchCount++
		c.consecutiveFailures = 0
		c.sameSlotRestarted = false
		c.lastSwitchAt = now
		c.mu.Unlock()
		return nil
	}

	// All failover candidates failed: restore previous slot and attempt restart so tunnel does not strand.
	prev := slots[prevIdx]
	c.inner.SetConfig(prev.Config)
	_ = c.inner.Start(ctx)
	return lastErr
}

func (c *FailoverController) tryFailback(ctx context.Context) {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	c.mu.Lock()
	prevIdx := c.activeIdx
	primary := c.slots[0]
	prev := c.slots[prevIdx]
	now := c.now()
	c.lastSwitchAt = now
	c.mu.Unlock()

	c.log.Info("attempting automatic failback to primary VPN slot",
		slog.String(logger.KeyOp, "failover"),
		slog.String(logger.KeyService, c.ID()),
		slog.String("slot", primary.Kind),
		slog.String(logger.KeyEndpoint, primary.Endpoint))

	c.inner.SetConfig(primary.Config)
	if err := c.inner.Start(ctx); err != nil {
		c.log.Warn("automatic failback failed; restoring standby slot",
			slog.String(logger.KeyOp, "failover"),
			slog.String("slot", prev.Kind),
			slog.Any(logger.KeyError, err))
		c.inner.SetConfig(prev.Config)
		_ = c.inner.Start(ctx)
		return
	}

	c.mu.Lock()
	c.activeIdx = 0
	c.switchCount++
	c.consecutiveFailures = 0
	c.sameSlotRestarted = false
	c.lastReason = "auto-failback"
	c.mu.Unlock()
}
