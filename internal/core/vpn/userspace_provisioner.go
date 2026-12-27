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
	"sync"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/core/supervisor"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
	"github.com/AmnisProject/amnis/pkg/parsers"
)

const (
	uapiSocketDir       = "/var/run/amneziawg"
	defaultUserspaceMTU = 1324
)

// UserspaceProvisioner manages an amneziawg-go userspace TUN tunnel via UAPI.
type UserspaceProvisioner struct {
	mu            sync.RWMutex
	opMu          sync.Mutex
	serviceID     string
	ifaceName     string
	routeID       uint32
	binPath       string
	sockDir       string
	net           netstack.Manager
	log           *logger.Logger
	status        supervisor.ServiceStatus
	cfg           *parsers.TransportConfig
	startedAt     time.Time
	liveHandshake bool
	maxStale      time.Duration
	startupGrace  time.Duration
	nowFn         func() time.Time
	procMutex     sync.Mutex
	cmd           *exec.Cmd
	procStop      context.CancelFunc
	procDone      chan struct{}
}

// NewUserspaceProvisioner creates a new userspace AWG 3.1+ provisioner.
func NewUserspaceProvisioner(id string, ns netstack.Manager, l *logger.Logger) *UserspaceProvisioner {
	return &UserspaceProvisioner{
		serviceID:    id,
		ifaceName:    "awg0",
		routeID:      1,
		binPath:      platform.DefaultPaths().AWGBin,
		sockDir:      uapiSocketDir,
		net:          ns,
		log:          l.WithComponent("vpn-uapi-" + id),
		status:       supervisor.StatusInactive,
		maxStale:     defaultHandshakeMaxStale,
		startupGrace: defaultHandshakeStartupGrace,
		nowFn:        time.Now,
	}
}

// SetInterfaceName overrides the default TUN interface name (awg0) before Start.
func (p *UserspaceProvisioner) SetInterfaceName(name string) {
	if !IsValidUserspaceIface(name) {
		return
	}
	p.mu.Lock()
	p.ifaceName = name
	p.mu.Unlock()
}

// SetRouteID assigns the logical PBR route ID (1..16) for this tunnel before Start.
func (p *UserspaceProvisioner) SetRouteID(id uint32) {
	if id == 0 {
		id = 1
	}
	p.mu.Lock()
	p.routeID = id
	p.mu.Unlock()
}

// ID returns the unique payload identifier.
func (p *UserspaceProvisioner) ID() string { return p.serviceID }

// KernelInterface returns the active userspace TUN interface name (e.g. "awg0").
func (p *UserspaceProvisioner) KernelInterface() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.ifaceName
}

// Name returns the human-readable name of the userspace service.
func (p *UserspaceProvisioner) Name() string { return "Userspace AWG 3.1 (" + p.serviceID + ")" }

// Status returns the current lifecycle state.
func (p *UserspaceProvisioner) Status() supervisor.ServiceStatus {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.status
}

// IsCritical returns true as VPN is the primary transport.
func (p *UserspaceProvisioner) IsCritical() bool { return true }

// SetConfig attaches the parsed transport configuration.
func (p *UserspaceProvisioner) SetConfig(cfg *parsers.TransportConfig) {
	p.mu.Lock()
	p.cfg = cfg
	p.mu.Unlock()
}

// PreStart ensures /dev/net/tun and an AmneziaWG 3.1+ amneziawg-go binary are present.
func (p *UserspaceProvisioner) PreStart(ctx context.Context) error {
	if err := ensureTunDevice(ctx); err != nil {
		return err
	}
	resolved, err := exec.LookPath(p.binPath)
	if err != nil {
		return fmt.Errorf("vpn-uapi: binary %s not found: %w", p.binPath, err)
	}
	if !hasBinaryMarker(resolved, "header_protection_key") {
		return fmt.Errorf("vpn-uapi: %s is legacy (< 3.1, missing header_protection_key); AmneziaWG 3.1+ Mode A binary is required", resolved)
	}
	return nil
}

// Start spawns amneziawg-go with a dedicated lifecycle context, applies UAPI config, and wires PBR.
func (p *UserspaceProvisioner) Start(ctx context.Context) error {
	p.opMu.Lock()
	defer p.opMu.Unlock()

	p.mu.Lock()
	cfg, iface := p.cfg, p.ifaceName
	p.status = supervisor.StatusStarting
	p.liveHandshake = false
	p.mu.Unlock()

	if cfg == nil {
		p.markCrashed()
		return errors.New("vpn-uapi: transport config not set")
	}

	uapiPayload, err := BuildUAPIConfig(cfg)
	if err != nil {
		p.markCrashed()
		return err
	}

	p.killProcess(ctx)

	sockPath := p.socketPath()
	_ = os.Remove(sockPath)
	_ = exec.CommandContext(ctx, "ip", "link", "del", iface).Run()

	procCtx, procCancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(procCtx, p.binPath, iface)
	cmd.Env = append(os.Environ(), "WG_PROCESS_FOREGROUND=1", "GOGC=200", "GOMEMLIMIT=24MiB")
	if err := cmd.Start(); err != nil {
		procCancel()
		p.markCrashed()
		return fmt.Errorf("vpn-uapi: failed to start %s: %w", p.binPath, err)
	}

	doneCh := make(chan struct{})
	go func() {
		defer close(doneCh)
		_ = cmd.Wait()
	}()

	p.procMutex.Lock()
	p.cmd, p.procStop, p.procDone = cmd, procCancel, doneCh
	p.procMutex.Unlock()

	if err := sendUAPI(ctx, sockPath, uapiPayload); err != nil {
		p.killProcess(ctx)
		p.markCrashed()
		return err
	}
	if err := p.configureTunnelDataPlane(ctx, cfg); err != nil {
		p.killProcess(ctx)
		p.markCrashed()
		return err
	}

	p.mu.Lock()
	p.status = supervisor.StatusRunning
	p.startedAt = p.now()
	p.mu.Unlock()
	p.log.Info("userspace AWG 3.1 tunnel active",
		slog.String(logger.KeyOp, logger.OpProvision),
		slog.String(logger.KeyIface, iface))
	return nil
}

func (p *UserspaceProvisioner) configureTunnelDataPlane(ctx context.Context, cfg *parsers.TransportConfig) error {
	p.mu.RLock()
	iface := p.ifaceName
	p.mu.RUnlock()
	var cidr string
	if len(cfg.Address) > 0 {
		cidr = cfg.Address[0]
	}
	mtu := cfg.MTU
	if mtu <= 0 {
		mtu = defaultUserspaceMTU
	}
	if err := p.net.Network().ConfigureInterface(iface, cidr, mtu); err != nil {
		return fmt.Errorf("vpn-uapi: failed to configure %s link: %w", iface, err)
	}
	return p.ReconcilePBR(ctx)
}

// ReconcilePBR re-applies NAT masquerade and PBR rules without restarting amneziawg-go.
func (p *UserspaceProvisioner) ReconcilePBR(ctx context.Context) error {
	p.mu.RLock()
	iface, routeID := p.ifaceName, p.routeID
	p.mu.RUnlock()
	if err := p.net.Firewall().EnableMasquerade(ctx, iface); err != nil {
		return fmt.Errorf("vpn-uapi: failed to enable masquerade on %s: %w", iface, err)
	}
	pol := config.ResolveRoutePolicy(routeID)
	pbrCfg := netstack.PBRConfig{
		TableID:   pol.TableID,
		Fwmark:    pol.Fwmark,
		Priority:  pol.Priority,
		Interface: iface,
		IPSetName: pol.IPSetName,
	}
	if err := p.net.PBR().Apply(ctx, pbrCfg); err != nil {
		return fmt.Errorf("vpn-uapi: pbr apply failed: %w", err)
	}
	return nil
}

func (p *UserspaceProvisioner) markCrashed() {
	p.mu.Lock()
	p.status = supervisor.StatusCrashed
	p.mu.Unlock()
}
