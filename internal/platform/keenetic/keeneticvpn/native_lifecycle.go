// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package keeneticvpn

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/supervisor"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
	"github.com/AmnisProject/amnis/internal/platform/rci"
	"github.com/AmnisProject/amnis/pkg/parsers"
)

// IsAmnisOwned reports whether a Keenetic RCI WireGuard interface is managed by Amnis.
func IsAmnisOwned(iface *rci.InterfaceStatus) bool {
	if iface == nil {
		return false
	}
	if iface.Type != TypeWireguard && !strings.HasPrefix(iface.ID, TypeWireguard) && !strings.HasPrefix(iface.ID, AmnisPrefix) {
		return false
	}
	desc := strings.TrimSpace(iface.Description)
	return desc == AmnisVPNDescription ||
		strings.HasPrefix(desc, AmnisVPNDescription+":") ||
		strings.HasPrefix(iface.ID, AmnisPrefix)
}

func sanitizeTag(raw string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	return strings.Trim(b.String(), "-_")
}

func (p *NativeProvisioner) interfaceDescription(cfg *parsers.TransportConfig) string {
	tag := sanitizeTag(p.serviceID)
	if tag == "" && cfg != nil {
		tag = sanitizeTag(cfg.Name)
	}
	if tag == "" {
		return AmnisVPNDescription
	}
	return AmnisVPNDescription + ":" + tag
}

func (p *NativeProvisioner) resolveOrAllocateRCIInterface(ctx context.Context, expectedDesc string) (id string, reused bool, err error) {
	ifaces, err := p.client.GetInterfaces(ctx)
	if err != nil {
		return "", false, fmt.Errorf("list interfaces: %w", err)
	}

	used := make(map[int]bool, len(ifaces))
	var legacyFallback string
	for i := range ifaces {
		iface := &ifaces[i]
		if idx, ok := wireguardIndex(iface); ok {
			used[idx] = true
		}
		if !IsAmnisOwned(iface) {
			continue
		}
		desc := strings.TrimSpace(iface.Description)
		if desc == expectedDesc {
			return iface.ID, true, nil
		}
		if desc == AmnisVPNDescription && legacyFallback == "" && strings.HasPrefix(iface.ID, TypeWireguard) {
			legacyFallback = iface.ID
		}
	}
	if legacyFallback != "" {
		return legacyFallback, true, nil
	}
	for idx := range 256 {
		if !used[idx] {
			return fmt.Sprintf("%s%d", TypeWireguard, idx), false, nil
		}
	}
	return "", false, fmt.Errorf("no free %s interface index available", TypeWireguard)
}

func wireguardIndex(iface *rci.InterfaceStatus) (int, bool) {
	if rest, ok := strings.CutPrefix(iface.ID, TypeWireguard); ok {
		if idx, err := strconv.Atoi(rest); err == nil && idx >= 0 {
			return idx, true
		}
	}
	if iface.Type == TypeWireguard && iface.Index >= 0 && strings.HasPrefix(iface.ID, TypeWireguard) {
		return iface.Index, true
	}
	return 0, false
}

// Stop removes the tunnel and cleans up the PBR data plane.
func (p *NativeProvisioner) Stop(ctx context.Context) error {
	p.mu.Lock()
	p.status = supervisor.StatusInactive
	p.startedAt = time.Time{}
	p.liveHandshake = false
	p.provisionedSig = ""
	p.mu.Unlock()
	return p.Teardown(ctx)
}

// Teardown cleans up both PBR data plane rules and the Amnis-owned RCI WireGuard interface for this provisioner.
func (p *NativeProvisioner) Teardown(ctx context.Context) error {
	start := time.Now()
	p.log.Warn("starting native VPN teardown", slog.String(logger.KeyOp, logger.OpTeardown))

	if err := p.net.PBR().Cleanup(ctx); err != nil {
		p.log.Warn("pbr cleanup warning", slog.Any(logger.KeyError, err))
	}

	if p.client == nil {
		return nil
	}

	p.mu.RLock()
	targetID := p.rciIfaceName
	cfg := p.cfg
	p.mu.RUnlock()

	ifaces, err := p.client.GetInterfaces(ctx)
	if err != nil {
		return fmt.Errorf("vpn: teardown failed to get interfaces: %w", err)
	}

	expectedDesc := p.interfaceDescription(cfg)
	var deleted int
	for i := range ifaces {
		iface := &ifaces[i]
		if !IsAmnisOwned(iface) {
			continue
		}
		matchesTarget := (targetID != "" && iface.ID == targetID) ||
			(targetID == "" && (strings.TrimSpace(iface.Description) == expectedDesc || strings.HasPrefix(iface.ID, AmnisPrefix)))
		if !matchesTarget {
			continue
		}
		p.log.Info("deleting Amnis VPN interface", slog.String(logger.KeyIface, iface.ID))
		if delErr := p.client.DeleteInterface(ctx, iface.ID); delErr != nil {
			continue
		}
		deleted++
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
	if p.client != nil {
		if ifaces, err := p.client.GetInterfaces(ctx); err == nil {
			for i := range ifaces {
				if ifaces[i].ID == rciName {
					if ifaces[i].Type == TypeWireguard || strings.HasPrefix(ifaces[i].ID, TypeWireguard) {
						if idx, ok := wireguardIndex(&ifaces[i]); ok {
							return fmt.Sprintf("nwg%d", idx)
						}
						return fmt.Sprintf("nwg%d", ifaces[i].Index)
					}
					return ifaces[i].ID
				}
			}
		}
	}
	if rest, ok := strings.CutPrefix(rciName, TypeWireguard); ok {
		if idx, err := strconv.Atoi(rest); err == nil && idx >= 0 {
			return fmt.Sprintf("nwg%d", idx)
		}
	}
	return rciName
}

// ReconcilePBR re-applies kernel PBR rules without recreating the RCI tunnel interface.
func (p *NativeProvisioner) ReconcilePBR(ctx context.Context) error {
	p.mu.RLock()
	cfg := p.cfg
	rciName := p.rciIfaceName
	kIface := p.kernelIface
	p.mu.RUnlock()
	if cfg == nil {
		return errors.New("vpn: cannot reconcile PBR without configuration")
	}
	if kIface == "" && rciName != "" {
		kIface = p.resolveKernelInterface(ctx, rciName)
	}
	if kIface == "" {
		return errors.New("vpn: cannot reconcile PBR before interface allocation")
	}
	return p.applyPBR(ctx, kIface)
}

func (p *NativeProvisioner) applyPBR(ctx context.Context, kernelIface string) error {
	p.mu.RLock()
	routeID := p.routeID
	p.mu.RUnlock()
	pol := config.ResolveRoutePolicy(routeID)
	pbrCfg := netstack.PBRConfig{
		TableID:   pol.TableID,
		Fwmark:    pol.Fwmark,
		Priority:  pol.Priority,
		Interface: kernelIface,
		IPSetName: pol.IPSetName,
	}
	if err := p.net.PBR().Apply(ctx, pbrCfg); err != nil {
		return fmt.Errorf("vpn: pbr configuration failed: %w", err)
	}
	return nil
}

func (p *NativeProvisioner) updateStatus(s supervisor.ServiceStatus) {
	p.mu.Lock()
	p.status = s
	p.mu.Unlock()
}
