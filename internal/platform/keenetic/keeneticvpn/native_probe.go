// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package keeneticvpn

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/core/vpn"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/rci"
)

const (
	nativeHandshakeMaxStale     = 4 * time.Minute
	nativeHandshakeStartupGrace = 3 * time.Minute
)

// HasLiveHandshake reports whether the last Probe observed a fresh RCI WireGuard handshake.
func (p *NativeProvisioner) HasLiveHandshake() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.liveHandshake
}

// Probe verifies tunnel connectivity and peer handshake freshness via RCI details=yes snapshot.
func (p *NativeProvisioner) Probe(ctx context.Context) error {
	p.mu.RLock()
	cfg := p.cfg
	ifaceName := p.rciIfaceName
	startedAt := p.startedAt
	maxStale := p.maxStale
	startupGrace := p.startupGrace
	now := p.now()
	p.mu.RUnlock()
	if cfg == nil {
		return nil
	}
	if maxStale <= 0 {
		maxStale = nativeHandshakeMaxStale
	}
	if startupGrace <= 0 {
		startupGrace = nativeHandshakeStartupGrace
	}

	ifaces, err := p.client.GetInterfaceSnapshot(ctx)
	if err != nil {
		return fmt.Errorf("vpn: probe failed to get interface snapshot: %w", err)
	}

	expectedDesc := p.interfaceDescription(cfg)
	for i := range ifaces {
		iface := &ifaces[i]
		matched := (ifaceName != "" && iface.ID == ifaceName) ||
			(ifaceName == "" && IsAmnisOwned(iface) && strings.TrimSpace(iface.Description) == expectedDesc)
		if !matched {
			continue
		}
		if !iface.Connected.Value() {
			p.setLiveHandshake(false)
			return fmt.Errorf("vpn: interface %s is disconnected", iface.ID)
		}
		live, hsErr := evaluateRCIPeerHandshake(iface, startedAt, now, maxStale, startupGrace)
		p.setLiveHandshake(live)
		return hsErr
	}
	p.setLiveHandshake(false)
	if ifaceName == "" {
		ifaceName = expectedDesc
	}
	return fmt.Errorf("vpn: interface %s not found", ifaceName)
}

func evaluateRCIPeerHandshake(
	iface *rci.InterfaceStatus,
	startedAt, now time.Time,
	maxStale, startupGrace time.Duration,
) (bool, error) {
	if iface.Wireguard == nil || len(iface.Wireguard.Peer) == 0 {
		if !startedAt.IsZero() && now.Sub(startedAt) > startupGrace {
			return false, fmt.Errorf("%w: interface %s reports no active peer telemetry after %s",
				vpn.ErrStaleHandshake, iface.ID, now.Sub(startedAt).Round(time.Second))
		}
		return false, nil
	}

	var (
		hasFresh bool
		hasAnyHS bool
		minAge   time.Duration
		rx, tx   int64
	)
	for i := range iface.Wireguard.Peer {
		peer := &iface.Wireguard.Peer[i]
		rx += peer.RXBytes
		tx += peer.TXBytes
		if peer.LastHandshake > 0 {
			age := normalizeRCIHandshakeAge(peer.LastHandshake, now)
			if !hasAnyHS || age < minAge {
				minAge = age
			}
			hasAnyHS = true
			if age <= maxStale {
				hasFresh = true
			}
			continue
		}
		if peer.Online.Value() {
			hasFresh = true
		}
	}

	if hasFresh {
		return true, nil
	}
	if hasAnyHS {
		return false, fmt.Errorf("%w: native peer handshake %s ago (rx=%d tx=%d)",
			vpn.ErrStaleHandshake, minAge.Round(time.Second), rx, tx)
	}
	if !startedAt.IsZero() && now.Sub(startedAt) > startupGrace {
		return false, fmt.Errorf("%w: no native handshake established %s after start (rx=%d tx=%d)",
			vpn.ErrStaleHandshake, now.Sub(startedAt).Round(time.Second), rx, tx)
	}
	return false, nil
}

func normalizeRCIHandshakeAge(raw int, now time.Time) time.Duration {
	if raw <= 0 {
		return 0
	}
	if raw >= 1_000_000_000 {
		age := now.Sub(time.Unix(int64(raw), 0))
		if age < 0 {
			return 0
		}
		return age
	}
	return time.Duration(raw) * time.Second
}

func (p *NativeProvisioner) setLiveHandshake(live bool) {
	p.mu.Lock()
	p.liveHandshake = live
	p.mu.Unlock()
}

func (p *NativeProvisioner) now() time.Time {
	if p.nowFn != nil {
		return p.nowFn()
	}
	return time.Now()
}

func configFingerprint(rciCfg rci.InterfaceConfig) string {
	if rciCfg.Wireguard == nil {
		return ""
	}
	raw, err := json.Marshal(struct {
		Peer []rci.WGPeerConfig `json:"peer,omitempty"`
		ASC  *rci.WGObfuscation `json:"asc,omitempty"`
	}{
		Peer: rciCfg.Wireguard.Peer,
		ASC:  rciCfg.Wireguard.ASC,
	})
	if err != nil {
		return ""
	}
	return string(raw)
}

func (p *NativeProvisioner) needsCleanRecreate(ctx context.Context, ifaceName, newSig string, want rci.InterfaceConfig) bool {
	p.mu.RLock()
	prevSig := p.provisionedSig
	p.mu.RUnlock()
	if prevSig != "" && newSig != "" && prevSig != newSig {
		return true
	}
	reader, ok := p.client.(interfaceConfigReader)
	if !ok || want.Wireguard == nil {
		return false
	}
	cur, err := reader.GetInterfaceConfig(ctx, ifaceName)
	if err != nil || cur == nil || cur.Wireguard == nil {
		return false
	}
	if len(cur.Wireguard.Peer) > 1 {
		return true
	}
	if len(cur.Wireguard.Peer) == 1 && len(want.Wireguard.Peer) == 1 &&
		strings.TrimSpace(cur.Wireguard.Peer[0].Key) != "" &&
		cur.Wireguard.Peer[0].Key != want.Wireguard.Peer[0].Key {
		return true
	}
	if cur.Wireguard.ASC != nil && want.Wireguard.ASC != nil &&
		!reflect.DeepEqual(cur.Wireguard.ASC, want.Wireguard.ASC) {
		return true
	}
	return false
}

func (p *NativeProvisioner) recreateInterfaceIfNeeded(ctx context.Context, ifaceName, newSig string, want rci.InterfaceConfig, reused bool) error {
	if !reused || !p.needsCleanRecreate(ctx, ifaceName, newSig, want) {
		return nil
	}
	p.log.Info("recreating native RCI interface to replace peer/ASC cleanly",
		slog.String(logger.KeyOp, logger.OpProvision),
		slog.String(logger.KeyIface, ifaceName))
	if err := p.client.DeleteInterface(ctx, ifaceName); err != nil {
		return fmt.Errorf("vpn: failed to reset existing RCI interface %s: %w", ifaceName, err)
	}
	_ = p.client.Save(ctx)
	return nil
}

func (p *NativeProvisioner) rollbackProvision(ctx context.Context, ifaceName string) {
	if err := p.net.PBR().Cleanup(ctx); err != nil {
		p.log.Warn("rollback PBR cleanup warning", slog.Any(logger.KeyError, err))
	}
	if p.client != nil && ifaceName != "" {
		_ = p.client.DeleteInterface(ctx, ifaceName)
		_ = p.client.Save(ctx)
	}
}
