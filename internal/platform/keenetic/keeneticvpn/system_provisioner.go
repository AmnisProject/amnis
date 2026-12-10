// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package keeneticvpn

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/supervisor"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
	"github.com/AmnisProject/amnis/internal/platform/rci"
)

// SystemProvisioner binds Amnis PBR routing to an existing Keenetic-managed VPN interface
// (e.g. Wireguard0 / nwg0) without creating, modifying, or deleting the underlying RCI tunnel.
type SystemProvisioner struct {
	mu          sync.RWMutex
	client      rci.KeeneticClient
	net         netstack.Manager
	log         *logger.Logger
	serviceID   string
	rciID       string
	kernelIface string
	routeID     uint32
	status      supervisor.ServiceStatus
	ifaceLookup func(string) (*net.Interface, error)
}

// NewSystemProvisioner creates a provisioner for an existing router-owned tunnel interface.
func NewSystemProvisioner(
	id, rciID, kernelIface string,
	client rci.KeeneticClient,
	ns netstack.Manager,
	l *logger.Logger,
) *SystemProvisioner {
	return &SystemProvisioner{
		serviceID:   id,
		rciID:       strings.TrimSpace(rciID),
		kernelIface: strings.TrimSpace(kernelIface),
		routeID:     1,
		client:      client,
		net:         ns,
		log:         l.WithComponent("vpn-" + id),
		status:      supervisor.StatusInactive,
		ifaceLookup: net.InterfaceByName,
	}
}

// SetRouteID assigns the logical PBR route ID (1..16) for this tunnel before Start.
func (p *SystemProvisioner) SetRouteID(id uint32) {
	if id == 0 {
		id = 1
	}
	p.mu.Lock()
	p.routeID = id
	p.mu.Unlock()
}

// KernelInterface returns the Linux netdev name bound by this provisioner (e.g. "nwg0").
func (p *SystemProvisioner) KernelInterface() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.kernelIface
}

// ID returns the unique identifier for this VPN payload.
func (p *SystemProvisioner) ID() string { return p.serviceID }

// Name returns the human-readable name of the service.
func (p *SystemProvisioner) Name() string {
	return fmt.Sprintf("System VPN (%s -> %s)", p.serviceID, p.KernelInterface())
}

// Status returns the current lifecycle state.
func (p *SystemProvisioner) Status() supervisor.ServiceStatus {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.status
}

// IsCritical returns true as the bound VPN interface is the primary transport.
func (p *SystemProvisioner) IsCritical() bool { return true }

// PreStart validates configuration without altering the router-managed RCI tunnel.
func (p *SystemProvisioner) PreStart(_ context.Context) error {
	if p.KernelInterface() == "" {
		return errors.New("vpn: system tunnel kernel interface is empty")
	}
	return nil
}

// Start waits for the existing tunnel netdev and applies Amnis kernel PBR rules.
func (p *SystemProvisioner) Start(ctx context.Context) error {
	p.updateStatus(supervisor.StatusStarting)

	iface := p.KernelInterface()
	if iface == "" {
		p.updateStatus(supervisor.StatusCrashed)
		return errors.New("vpn: system tunnel kernel interface is empty")
	}
	if p.net == nil {
		p.updateStatus(supervisor.StatusCrashed)
		return errors.New("vpn: netstack manager not initialized")
	}

	waitCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := p.net.Network().WaitInterface(waitCtx, iface); err != nil {
		p.updateStatus(supervisor.StatusCrashed)
		return fmt.Errorf("vpn: system interface %s not ready: %w", iface, err)
	}

	if err := p.applyPBR(ctx, iface); err != nil {
		p.updateStatus(supervisor.StatusCrashed)
		return err
	}

	p.updateStatus(supervisor.StatusRunning)
	p.log.Info("bound PBR to existing system VPN interface",
		slog.String(logger.KeyOp, logger.OpProvision),
		slog.String(logger.KeyIface, iface),
		slog.Int(logger.KeyTable, config.ResolveRoutePolicy(p.getRouteID()).TableID))
	return nil
}

// ReconcilePBR re-applies kernel PBR rules in place without touching the RCI interface.
func (p *SystemProvisioner) ReconcilePBR(ctx context.Context) error {
	iface := p.KernelInterface()
	if iface == "" {
		return errors.New("vpn: cannot reconcile PBR with empty system interface")
	}
	return p.applyPBR(ctx, iface)
}

// Probe verifies that the underlying router-managed tunnel is up and connected.
func (p *SystemProvisioner) Probe(ctx context.Context) error {
	p.mu.RLock()
	rciID := p.rciID
	ifaceName := p.kernelIface
	lookup := p.ifaceLookup
	p.mu.RUnlock()

	if rciID != "" && p.client != nil {
		ifaces, err := p.client.GetInterfaces(ctx)
		if err != nil {
			return fmt.Errorf("vpn: system probe failed to get interfaces: %w", err)
		}
		for i := range ifaces {
			if strings.EqualFold(ifaces[i].ID, rciID) {
				if !ifaces[i].Connected.Value() {
					return fmt.Errorf("vpn: system interface %s is disconnected", rciID)
				}
				return nil
			}
		}
		return fmt.Errorf("vpn: system interface %s not found in RCI", rciID)
	}

	if lookup == nil {
		lookup = net.InterfaceByName
	}
	iface, err := lookup(ifaceName)
	if err != nil {
		return fmt.Errorf("vpn: system interface %s lookup failed: %w", ifaceName, err)
	}
	if (iface.Flags & net.FlagUp) == 0 {
		return fmt.Errorf("vpn: system interface %s is down", ifaceName)
	}
	return nil
}

// Stop marks the system VPN payload inactive without wiping shared firewall chains or sibling tunnels.
func (p *SystemProvisioner) Stop(_ context.Context) error {
	p.updateStatus(supervisor.StatusInactive)
	p.log.Info("detaching PBR from system VPN interface",
		slog.String(logger.KeyOp, logger.OpTeardown),
		slog.String(logger.KeyIface, p.KernelInterface()))
	return nil
}

func (p *SystemProvisioner) applyPBR(ctx context.Context, kernelIface string) error {
	pol := config.ResolveRoutePolicy(p.getRouteID())
	pbrCfg := netstack.PBRConfig{
		TableID:   pol.TableID,
		Fwmark:    pol.Fwmark,
		Priority:  pol.Priority,
		Interface: kernelIface,
		IPSetName: pol.IPSetName,
	}
	if err := p.net.PBR().Apply(ctx, pbrCfg); err != nil {
		return fmt.Errorf("vpn: system pbr configuration failed: %w", err)
	}
	return nil
}

func (p *SystemProvisioner) getRouteID() uint32 {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.routeID
}

func (p *SystemProvisioner) updateStatus(s supervisor.ServiceStatus) {
	p.mu.Lock()
	p.status = s
	p.mu.Unlock()
}
