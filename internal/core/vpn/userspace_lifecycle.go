// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"time"

	"github.com/AmnisProject/amnis/internal/core/supervisor"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

var _ supervisor.SelfHealer = (*UserspaceProvisioner)(nil)

// IsValidUserspaceIface reports whether name is a safe userspace AmneziaWG interface name (awg0..awg99).
func IsValidUserspaceIface(name string) bool {
	if len(name) < 4 || len(name) > 5 || name[:3] != "awg" {
		return false
	}
	for i := 3; i < len(name); i++ {
		if name[i] < '0' || name[i] > '9' {
			return false
		}
	}
	return true
}

// HasLiveHandshake reports whether the last successful Probe observed a fresh peer handshake
// (as opposed to merely passing within the initial startup grace window).
func (p *UserspaceProvisioner) HasLiveHandshake() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.liveHandshake
}

// Stop terminates the userspace daemon and cleans up socket files without wiping sibling tunnels.
func (p *UserspaceProvisioner) Stop(ctx context.Context) error {
	p.opMu.Lock()
	defer p.opMu.Unlock()

	p.mu.Lock()
	p.status = supervisor.StatusInactive
	p.startedAt = time.Time{}
	p.liveHandshake = false
	p.mu.Unlock()
	p.killProcess(ctx)
	return nil
}

func (p *UserspaceProvisioner) killProcess(ctx context.Context) {
	p.procMutex.Lock()
	cmd, stop, done := p.cmd, p.procStop, p.procDone
	p.cmd, p.procStop, p.procDone = nil, nil, nil
	p.procMutex.Unlock()

	if stop != nil {
		stop()
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	}

	p.mu.RLock()
	iface := p.ifaceName
	p.mu.RUnlock()

	cleanCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_ = exec.CommandContext(cleanCtx, "ip", "link", "del", iface).Run()
	_ = os.Remove(p.socketPath())
}

// Probe verifies that amneziawg-go is alive, responds to UAPI get=1,
// and maintains a fresh peer handshake within the staleness threshold.
func (p *UserspaceProvisioner) Probe(ctx context.Context) error {
	p.procMutex.Lock()
	done := p.procDone
	p.procMutex.Unlock()
	if done != nil {
		select {
		case <-done:
			return errors.New("vpn-uapi: amneziawg-go process has exited")
		default:
		}
	}

	st, err := queryUAPIStatus(ctx, p.socketPath())
	if err != nil {
		return err
	}

	p.mu.RLock()
	startedAt := p.startedAt
	maxStale := p.maxStale
	startupGrace := p.startupGrace
	now := p.now()
	p.mu.RUnlock()

	err = evaluateHandshakeFreshness(st, startedAt, now, maxStale, startupGrace)
	p.mu.Lock()
	p.liveHandshake = (err == nil && st.LastHandshakeSec > 0)
	p.mu.Unlock()
	return err
}

// Recover performs a targeted restart of the userspace amneziawg-go daemon
// to clear stale NAT mappings or wedged handshakes without touching router DNS/RCI state.
func (p *UserspaceProvisioner) Recover(ctx context.Context) error {
	p.mu.RLock()
	iface := p.ifaceName
	p.mu.RUnlock()

	p.log.Warn("restarting stalled userspace AWG tunnel",
		slog.String(logger.KeyOp, logger.OpReconcile),
		slog.String(logger.KeyIface, iface))
	return p.Start(ctx)
}

func (p *UserspaceProvisioner) socketPath() string {
	p.mu.RLock()
	dir, iface := p.sockDir, p.ifaceName
	p.mu.RUnlock()
	if dir == "" {
		dir = uapiSocketDir
	}
	return fmt.Sprintf("%s/%s.sock", dir, iface)
}

func (p *UserspaceProvisioner) now() time.Time {
	if p.nowFn != nil {
		return p.nowFn()
	}
	return time.Now()
}
