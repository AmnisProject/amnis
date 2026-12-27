// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package keeneticvpn

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/rci"
)

func expectedDescriptionForID(connID string) string {
	tag := sanitizeTag(connID)
	if tag == "" {
		return AmnisVPNDescription
	}
	return AmnisVPNDescription + ":" + tag
}

func kernelNameForInterface(iface *rci.InterfaceStatus) string {
	if iface == nil {
		return ""
	}
	if iface.Type == TypeWireguard || strings.HasPrefix(iface.ID, TypeWireguard) {
		if idx, ok := wireguardIndex(iface); ok {
			return fmt.Sprintf("nwg%d", idx)
		}
		return fmt.Sprintf("nwg%d", iface.Index)
	}
	return iface.ID
}

// CleanupOrphanedNativeInterfaces deletes Amnis-owned RCI WireGuard interfaces that are
// no longer referenced by any active native connection (e.g. after switching native -> userspace).
// User-created interfaces (e.g. Wireguard0 without Amnis-Native-VPN description) are never touched.
func CleanupOrphanedNativeInterfaces(
	ctx context.Context,
	client rci.KeeneticClient,
	activeNativeIDs map[string]struct{},
	l *logger.Logger,
) int {
	if client == nil {
		return 0
	}
	ifaces, err := client.GetInterfaces(ctx)
	if err != nil {
		if l != nil {
			l.Warn("failed to list interfaces for orphaned native sweep", slog.Any(logger.KeyError, err))
		}
		return 0
	}

	keepDescs := make(map[string]struct{}, len(activeNativeIDs))
	for id := range activeNativeIDs {
		keepDescs[expectedDescriptionForID(id)] = struct{}{}
	}

	deleted := 0
	for i := range ifaces {
		iface := &ifaces[i]
		if !IsAmnisOwned(iface) {
			continue
		}
		desc := strings.TrimSpace(iface.Description)
		if len(keepDescs) > 0 {
			if _, keep := keepDescs[desc]; keep {
				continue
			}
			if desc == AmnisVPNDescription && strings.HasPrefix(iface.ID, TypeWireguard) {
				continue
			}
		}
		if err := client.DeleteInterface(ctx, iface.ID); err != nil {
			if l != nil {
				l.Warn("failed to delete orphaned native VPN interface",
					slog.String(logger.KeyIface, iface.ID),
					slog.Any(logger.KeyError, err))
			}
			continue
		}
		deleted++
		if l != nil {
			l.Info("removed orphaned Amnis native VPN interface",
				slog.String(logger.KeyOp, logger.OpCleanup),
				slog.String(logger.KeyIface, iface.ID),
				slog.String("description", desc))
		}
	}

	if deleted > 0 {
		if err := client.Save(ctx); err != nil && l != nil {
			l.Warn("failed to save RCI config after orphaned native sweep", slog.Any(logger.KeyError, err))
		}
	}
	return deleted
}

// ResolveOwnedKernelInterface resolves the Linux netdev name (e.g. "nwg1") for an Amnis-owned
// RCI interface matching connID. authoritative is true whenever RCI responded cleanly so callers
// avoid falling back to unrelated user-owned nwg* interfaces.
func ResolveOwnedKernelInterface(ctx context.Context, client rci.KeeneticClient, connID string) (iface string, authoritative bool) {
	if client == nil {
		return "", false
	}
	ifaces, err := client.GetInterfaces(ctx)
	if err != nil {
		return "", false
	}

	expectedDesc := expectedDescriptionForID(connID)
	var legacyFallback string
	var anyOwned string
	ownedCount := 0
	for i := range ifaces {
		cur := &ifaces[i]
		if !IsAmnisOwned(cur) {
			continue
		}
		kName := kernelNameForInterface(cur)
		ownedCount++
		if anyOwned == "" {
			anyOwned = kName
		}
		desc := strings.TrimSpace(cur.Description)
		if desc == expectedDesc {
			return kName, true
		}
		if desc == AmnisVPNDescription && legacyFallback == "" {
			legacyFallback = kName
		}
	}
	if legacyFallback != "" {
		return legacyFallback, true
	}
	if connID == "" && ownedCount == 1 {
		return anyOwned, true
	}
	return "", true
}

type interfaceConfigReader interface {
	GetInterfaceConfig(ctx context.Context, name string) (*rci.RunningInterfaceConfig, error)
}

// verifyAppliedASC reads back show/rc/interface/<name> after EnsureInterface to confirm
// KeeneticOS actually persisted AWG 3.1+ wireguard.asc parameters instead of silently
// leaving a plain-WireGuard tunnel that drops all handshakes (RX: 0 B).
func (p *NativeProvisioner) verifyAppliedASC(ctx context.Context, ifaceName string, want rci.InterfaceConfig) error {
	if want.Wireguard == nil || want.Wireguard.ASC == nil || want.Wireguard.ASC.HeaderProtectionKey == "" {
		return nil
	}
	reader, ok := p.client.(interfaceConfigReader)
	if !ok {
		return nil
	}
	applied, err := reader.GetInterfaceConfig(ctx, ifaceName)
	if err != nil {
		p.log.Warn("failed to read back native wireguard.asc config",
			slog.String(logger.KeyIface, ifaceName),
			slog.Any(logger.KeyError, err))
		return nil
	}
	if applied == nil || applied.Wireguard == nil || applied.Wireguard.ASC == nil ||
		strings.TrimSpace(applied.Wireguard.ASC.HeaderProtectionKey) == "" {
		_ = p.client.DeleteInterface(ctx, ifaceName)
		_ = p.client.Save(ctx)
		return fmt.Errorf("vpn: KeeneticOS RCI did not persist AWG 3.1+ wireguard.asc on %s (HeaderProtectionKey missing); switch to '--backend userspace'", ifaceName)
	}
	return nil
}
