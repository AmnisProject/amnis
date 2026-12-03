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

// Stop terminates the userspace daemon and cleans up PBR rules and socket files.
func (p *UserspaceProvisioner) Stop(ctx context.Context) error {
	p.mu.Lock()
	p.status = supervisor.StatusInactive
	p.startedAt = time.Time{}
	p.mu.Unlock()
	_ = p.net.PBR().Cleanup(ctx)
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

	cleanCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_ = exec.CommandContext(cleanCtx, "ip", "link", "del", p.ifaceName).Run()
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

	return evaluateHandshakeFreshness(st, startedAt, now, maxStale, startupGrace)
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
