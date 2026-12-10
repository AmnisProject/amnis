// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package keeneticvpn

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/core/supervisor"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

// Stop removes the tunnel and cleans up the PBR data plane.
func (p *NativeProvisioner) Stop(ctx context.Context) error {
	p.updateStatus(supervisor.StatusInactive)
	return p.Teardown(ctx)
}

// Probe verifies tunnel connectivity via RCI interface state.
func (p *NativeProvisioner) Probe(ctx context.Context) error {
	p.mu.RLock()
	cfg := p.cfg
	p.mu.RUnlock()
	if cfg == nil {
		return nil
	}

	ifaces, err := p.client.GetInterfaces(ctx)
	if err != nil {
		return fmt.Errorf("vpn: probe failed to get interfaces: %w", err)
	}

	ifaceName := AmnisPrefix + cfg.Name
	for i := range ifaces {
		if ifaces[i].ID == ifaceName {
			if !ifaces[i].Connected.Value() {
				return fmt.Errorf("vpn: interface %s is disconnected", ifaceName)
			}
			return nil
		}
	}
	return fmt.Errorf("vpn: interface %s not found", ifaceName)
}

// Teardown cleans up both PBR data plane rules and Amnis-owned RCI WireGuard interfaces.
func (p *NativeProvisioner) Teardown(ctx context.Context) error {
	start := time.Now()
	p.log.Warn("starting native VPN teardown", slog.String(logger.KeyOp, logger.OpTeardown))

	if err := p.net.PBR().Cleanup(ctx); err != nil {
		p.log.Warn("pbr cleanup warning", slog.Any(logger.KeyError, err))
	}

	if p.client == nil {
		return nil
	}

	ifaces, err := p.client.GetInterfaces(ctx)
	if err != nil {
		return fmt.Errorf("vpn: teardown failed to get interfaces: %w", err)
	}

	var deleted int
	for i := range ifaces {
		iface := ifaces[i]
		if iface.Type == TypeWireguard && strings.HasPrefix(iface.ID, AmnisPrefix) {
			p.log.Info("deleting Amnis VPN interface", slog.String(logger.KeyIface, iface.ID))
			if delErr := p.client.DeleteInterface(ctx, iface.ID); delErr != nil {
				continue
			}
			deleted++
		}
	}

	if deleted > 0 {
		p.log.Info("VPN cleanup complete",
			slog.String(logger.KeyOp, logger.OpCleanup),
			slog.Int(logger.KeyBytes, deleted),
			slog.Duration(logger.KeyTook, time.Since(start)))
		return p.client.Save(ctx)
	}
	return nil
}

func (p *NativeProvisioner) resolveKernelInterface(ctx context.Context, rciName string) string {
	if p.client == nil {
		return rciName
	}
	ifaces, err := p.client.GetInterfaces(ctx)
	if err != nil {
		return rciName
	}
	for i := range ifaces {
		if ifaces[i].ID == rciName {
			if ifaces[i].Type == TypeWireguard {
				return fmt.Sprintf("nwg%d", ifaces[i].Index)
			}
			return ifaces[i].ID
		}
	}
	return rciName
}
