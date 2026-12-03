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

var (
	_ FailoverTarget        = (*UserspaceProvisioner)(nil)
	_ FailoverTarget        = (*NativeProvisioner)(nil)
	_ supervisor.SelfHealer = (*FailoverController)(nil)
)

// FailoverController wraps a VPN FailoverTarget with anti-flap multi-path failover and optional auto-failback.
type FailoverController struct {
	mu                  sync.RWMutex
	inner               FailoverTarget
	cfg                 config.FailoverConfig
	slots               []FailoverSlot
	activeIdx           int
	consecutiveFailures int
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
	return c.inner.Stop(ctx)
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
	c.consecutiveFailures = 0
	shouldFailback := c.cfg.Enabled && c.cfg.AutoFailback &&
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
	c.mu.Lock()
	if !c.cfg.Enabled || len(c.slots) <= 1 || c.consecutiveFailures < c.cfg.EffectiveThreshold() {
		c.mu.Unlock()
		return c.inner.Start(ctx)
	}
	now := c.now()
	if !c.lastSwitchAt.IsZero() && now.Sub(c.lastSwitchAt) < c.cfg.EffectiveCooldown() {
		c.mu.Unlock()
		return c.inner.Start(ctx)
	}
	prevIdx := c.activeIdx
	nextIdx := (c.activeIdx + 1) % len(c.slots)
	next := c.slots[nextIdx]
	reason := c.lastReason
	c.mu.Unlock()

	c.log.Warn("switching VPN tunnel to failover candidate",
		slog.String(logger.KeyOp, "failover"),
		slog.String(logger.KeyService, c.ID()),
		slog.String("slot", next.Kind),
		slog.String(logger.KeyEndpoint, next.Endpoint),
		slog.String(logger.KeyReason, reason))

	c.inner.SetConfig(next.Config)
	if err := c.inner.Start(ctx); err != nil {
		// Restore previous config pointer so subsequent retries remain consistent.
		c.mu.RLock()
		prev := c.slots[prevIdx]
		c.mu.RUnlock()
		c.inner.SetConfig(prev.Config)
		return fmt.Errorf("vpn-failover: switch to %s (%s) failed: %w", next.Kind, next.Endpoint, err)
	}

	c.mu.Lock()
	c.activeIdx = nextIdx
	c.switchCount++
	c.consecutiveFailures = 0
	c.lastSwitchAt = now
	c.mu.Unlock()
	return nil
}

func (c *FailoverController) tryFailback(ctx context.Context) {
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
	c.lastReason = "auto-failback"
	c.mu.Unlock()
}

// State returns a thread-safe snapshot of the failover controller state.
func (c *FailoverController) State() FailoverState {
	if c == nil {
		return FailoverState{}
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	st := FailoverState{
		Enabled:             c.cfg.Enabled,
		Mode:                c.cfg.EffectiveMode(),
		FailoverActive:      c.activeIdx != 0,
		SlotsCount:          len(c.slots),
		SwitchCount:         c.switchCount,
		ConsecutiveFailures: c.consecutiveFailures,
		LastSwitchAt:        c.lastSwitchAt,
		LastReason:          c.lastReason,
	}
	if c.activeIdx >= 0 && c.activeIdx < len(c.slots) {
		active := c.slots[c.activeIdx]
		st.ActiveKind = active.Kind
		st.ActiveProfile = active.Profile
		st.ActiveEndpoint = active.Endpoint
	}
	return st
}

func (c *FailoverController) now() time.Time {
	if c.nowFn != nil {
		return c.nowFn()
	}
	return time.Now()
}
