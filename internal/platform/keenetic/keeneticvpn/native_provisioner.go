// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package keeneticvpn orchestrates KeeneticOS HTTP RCI native and system-managed WireGuard/AmneziaWG tunnels.
package keeneticvpn

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/supervisor"
	"github.com/AmnisProject/amnis/internal/core/vpn"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
	"github.com/AmnisProject/amnis/internal/platform/rci"
	"github.com/AmnisProject/amnis/pkg/parsers"
)

var _ vpn.FailoverTarget = (*NativeProvisioner)(nil)

const (
	// AmnisVPNDescription tags Keenetic RCI interfaces managed by Amnis.
	AmnisVPNDescription = "Amnis-Native-VPN"
	// DefaultMTU prevents fragmentation across common WAN uplinks.
	DefaultMTU = "1324"
	// TypeWireguard is the Keenetic RCI interface type for WireGuard/AmneziaWG tunnels.
	TypeWireguard = "Wireguard"
	// AmnisPrefix prefixes all RCI interface IDs created by Amnis.
	AmnisPrefix = "Amnis_"
)

// NativeProvisioner manages a native KeeneticOS 5.2+ AmneziaWG 3.1+ tunnel via HTTP RCI and Netlink PBR.
type NativeProvisioner struct {
	mu           sync.RWMutex
	client       rci.KeeneticClient
	net          netstack.Manager
	log          *logger.Logger
	serviceID    string
	routeID      uint32
	rciIfaceName string
	kernelIface  string
	onRefresh    func(context.Context)

	status supervisor.ServiceStatus
	cfg    *parsers.TransportConfig
}

// NewNativeProvisioner creates a native RCI VPN provisioner for the given service ID.
func NewNativeProvisioner(id string, client rci.KeeneticClient, ns netstack.Manager, l *logger.Logger) *NativeProvisioner {
	return &NativeProvisioner{
		serviceID: id,
		routeID:   1,
		client:    client,
		net:       ns,
		log:       l.WithComponent("vpn-" + id),
		status:    supervisor.StatusInactive,
	}
}

// SetRouteID assigns the logical PBR route ID (1..16) for this tunnel before Start.
func (p *NativeProvisioner) SetRouteID(id uint32) {
	if id == 0 {
		id = 1
	}
	p.mu.Lock()
	p.routeID = id
	p.mu.Unlock()
}

// SetRefreshHook sets an optional callback invoked after the tunnel interface appears in the kernel.
func (p *NativeProvisioner) SetRefreshHook(fn func(context.Context)) {
	p.mu.Lock()
	p.onRefresh = fn
	p.mu.Unlock()
}

// ID returns the unique identifier for this VPN payload.
func (p *NativeProvisioner) ID() string { return p.serviceID }

// KernelInterface returns the active Linux netdev name (e.g. "nwg1") resolved after provisioning.
func (p *NativeProvisioner) KernelInterface() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.kernelIface
}

// RCIInterface returns the allocated Keenetic RCI interface ID (e.g. "Wireguard1").
func (p *NativeProvisioner) RCIInterface() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.rciIfaceName
}

// Name returns the human-readable name of the service.
func (p *NativeProvisioner) Name() string { return "Keenetic Native VPN (" + p.serviceID + ")" }

// Status returns the current lifecycle state.
func (p *NativeProvisioner) Status() supervisor.ServiceStatus {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.status
}

// IsCritical returns true as VPN is the primary transport.
func (p *NativeProvisioner) IsCritical() bool { return true }

// SetConfig attaches the parsed transport configuration to the provisioner.
func (p *NativeProvisioner) SetConfig(cfg *parsers.TransportConfig) {
	p.mu.Lock()
	p.cfg = cfg
	p.mu.Unlock()
}

// PreStart validates RCI client readiness before provisioning without wiping shared firewall chains.
func (p *NativeProvisioner) PreStart(_ context.Context) error {
	p.log.Info("preparing native VPN environment", slog.String(logger.KeyOp, logger.OpBootstrap))
	if p.client == nil {
		return errors.New("vpn: RCI client not initialized")
	}
	return nil
}

// Start creates the native RCI tunnel and applies kernel PBR routing rules.
func (p *NativeProvisioner) Start(ctx context.Context) error {
	p.mu.Lock()
	cfg := p.cfg
	p.status = supervisor.StatusStarting
	p.mu.Unlock()

	if cfg == nil {
		p.updateStatus(supervisor.StatusCrashed)
		return errors.New("vpn: transport configuration not set")
	}

	if err := p.Provision(ctx, cfg); err != nil {
		p.updateStatus(supervisor.StatusCrashed)
		return err
	}

	p.updateStatus(supervisor.StatusRunning)
	return nil
}

// Provision configures the native Keenetic RCI tunnel via JSON and brings up the PBR data plane.
func (p *NativeProvisioner) Provision(ctx context.Context, cfg *parsers.TransportConfig) error {
	start := time.Now()
	if p.client == nil {
		return errors.New("vpn: RCI client not initialized")
	}
	if cfg == nil {
		return errors.New("vpn: transport configuration is nil")
	}

	desc := p.interfaceDescription(cfg)
	ifaceName, err := p.resolveOrAllocateRCIInterface(ctx, desc)
	if err != nil {
		return fmt.Errorf("vpn: failed to allocate RCI interface: %w", err)
	}
	p.mu.Lock()
	p.rciIfaceName = ifaceName
	p.mu.Unlock()

	p.log.Info("provisioning native AWG 3.1 tunnel",
		slog.String(logger.KeyOp, logger.OpProvision),
		slog.String(logger.KeyIface, ifaceName))

	rciCfg := p.mapToRCIConfig(ifaceName, cfg)
	if err := p.client.EnsureInterface(ctx, rciCfg); err != nil {
		return fmt.Errorf("vpn: failed to ensure interface via RCI: %w", err)
	}
	if err := p.verifyAppliedASC(ctx, ifaceName, rciCfg); err != nil {
		return err
	}
	kernelIface := p.resolveKernelInterface(ctx, ifaceName)
	p.mu.Lock()
	p.kernelIface = kernelIface
	p.mu.Unlock()

	waitCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := p.net.Network().WaitInterface(waitCtx, kernelIface); err != nil {
		return fmt.Errorf("vpn: kernel interface sync failed for %s: %w", kernelIface, err)
	}

	p.mu.RLock()
	refreshHook := p.onRefresh
	p.mu.RUnlock()
	if refreshHook != nil {
		refreshHook(ctx)
	}

	if err := p.applyPBR(ctx, kernelIface); err != nil {
		return err
	}

	p.log.Info("native VPN successfully provisioned",
		slog.String(logger.KeyOp, logger.OpProvision),
		slog.String(logger.KeyIface, kernelIface),
		slog.Duration(logger.KeyTook, time.Since(start)))
	return nil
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
