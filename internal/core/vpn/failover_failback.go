// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"context"
	"log/slog"
	"time"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

const (
	defaultFailbackVerifyTimeout = 10 * time.Second
	defaultFailbackPollInterval  = 1 * time.Second
)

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

	if !c.verifySlotHandshake(ctx) {
		c.log.Warn("automatic failback primary has no live handshake; restoring standby slot",
			slog.String(logger.KeyOp, "failover"),
			slog.String(logger.KeyService, c.ID()),
			slog.String("slot", prev.Kind),
			slog.String(logger.KeyEndpoint, prev.Endpoint))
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

// verifySlotHandshake confirms that a handshakeReporter target actually achieves a live
// WireGuard/AmneziaWG handshake after switching back to primary, avoiding blind outages
// when the primary VPS is still unreachable.
func (c *FailoverController) verifySlotHandshake(ctx context.Context) bool {
	hr, ok := c.inner.(handshakeReporter)
	if !ok {
		return true
	}

	timeout := c.failbackVerifyTimeout
	if timeout <= 0 {
		timeout = defaultFailbackVerifyTimeout
	}
	interval := c.failbackPollInterval
	if interval <= 0 {
		interval = defaultFailbackPollInterval
	}

	if err := c.inner.Probe(ctx); err == nil && hr.HasLiveHandshake() {
		return true
	}

	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return false
		case <-deadline.C:
			return false
		case <-ticker.C:
			if err := c.inner.Probe(ctx); err == nil && hr.HasLiveHandshake() {
				return true
			}
		}
	}
}
