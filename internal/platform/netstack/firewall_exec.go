// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package netstack

import (
	"context"
	"fmt"
	"log/slog"
	"os/exec"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

const (
	defaultMangleRetryDelay = 150 * time.Millisecond
	maxMangleFlushRetries   = 3
)

// Commander defines the abstraction for executing system commands.
type Commander interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
}

type realCommander struct{}

func (c *realCommander) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if name == "iptables" {
		args = append([]string{"-w"}, args...)
	}
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

// deleteAll loops iptables -D up to a bounded count to remove duplicate rules safely.
func (m *iptablesManager) deleteAll(ctx context.Context, args ...string) {
	for range 8 {
		if err := m.run(ctx, args...); err != nil {
			return
		}
	}
}

func (m *iptablesManager) ensureRule(ctx context.Context, args []string) (bool, error) {
	var checkArgs []string
	if len(args) > 4 && args[2] == "-I" {
		checkArgs = make([]string, 0, len(args)-1)
		checkArgs = append(checkArgs, args[0], args[1], "-C", args[3])
		checkArgs = append(checkArgs, args[5:]...)
	} else {
		checkArgs = make([]string, len(args))
		copy(checkArgs, args)
		checkArgs[2] = "-C"
	}

	if err := m.run(ctx, checkArgs...); err == nil {
		return false, nil
	}
	return true, m.run(ctx, args...)
}

func (m *iptablesManager) run(ctx context.Context, args ...string) error {
	const name = "iptables"
	out, err := m.exec.Run(ctx, name, args...)
	if err != nil {
		if strings.Contains(string(out), "Chain already exists") {
			return nil
		}
		return fmt.Errorf("command %s %v failed: %s (%w)", name, args, string(out), err)
	}
	return nil
}

// isMissingChainError detects KeeneticOS NDM asynchronous mangle table flushes
// that wipe AMNIS_MANGLE / AMNIS_DEVICES / AMNIS_S2S mid-apply and cause iptables
// (including v1.4.21 on Kernel 4.9) to fail with "No chain/target/match" or "Couldn't load target".
func isMissingChainError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "No chain/target/match") ||
		strings.Contains(msg, "Couldn't load target")
}

func (m *iptablesManager) mangleRetryDelay() time.Duration {
	if m.retryDelay < 0 {
		return 0
	}
	if m.retryDelay > 0 {
		return m.retryDelay
	}
	return defaultMangleRetryDelay
}

func waitMangleRetry(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (m *iptablesManager) retryOnChainFlush(ctx context.Context, op string, fn func() error) error {
	var lastErr error
	for attempt := 0; attempt <= maxMangleFlushRetries; attempt++ {
		if attempt > 0 {
			if err := waitMangleRetry(ctx, m.mangleRetryDelay()*time.Duration(attempt)); err != nil {
				return fmt.Errorf("firewall: retry cancelled after mangle flush: %w", err)
			}
			m.log.Warn("retrying firewall apply after concurrent NDM chain flush",
				slog.String(logger.KeyOp, op),
				slog.Int(logger.KeyRetry, attempt))
		}
		err := fn()
		if err == nil || !isMissingChainError(err) {
			return err
		}
		lastErr = err
	}
	return lastErr
}

// ApplyMangleRules idempotently installs AMNIS_MANGLE and retries if KeeneticOS NDM
// asynchronously flushes the mangle table mid-apply while provisioning Wireguard<N>.
func (m *iptablesManager) ApplyMangleRules(ctx context.Context, mark uint32, ipsetName string) error {
	attempt := 0
	return m.retryOnChainFlush(ctx, "firewall-apply", func() error {
		flushBefore := attempt > 0
		attempt++
		return m.applyMangleRulesOnce(ctx, mark, ipsetName, flushBefore)
	})
}

func (m *iptablesManager) trackMark(mark uint32) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.appliedMarks == nil {
		m.appliedMarks = make(map[uint32]struct{})
	}
	m.appliedMarks[mark] = struct{}{}
	return len(m.appliedMarks)
}

func (m *iptablesManager) wasSaveRuleApplied() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.saveRuleApplied
}

func (m *iptablesManager) markSaveRuleApplied() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.saveRuleApplied = true
}
