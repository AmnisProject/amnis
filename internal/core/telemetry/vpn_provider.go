// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package telemetry

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultVPNRefreshTTL = 3 * time.Second
	defaultVPNTimeout    = 2 * time.Second
)

// VPNTunnelState describes a live VPN tunnel snapshot reported by a platform or local UAPI probe.
type VPNTunnelState struct {
	HandshakeAge time.Duration
	RxBytes      uint64
	TxBytes      uint64
	Active       bool
	Protocol     string
	Endpoint     string
	Iface        string
}

// TunnelProbe queries a platform-specific tunnel controller (e.g. Keenetic RCI) for active VPN state.
// Returning ok=false indicates a transient probe failure so cached state is retained.
type TunnelProbe func(ctx context.Context) (VPNTunnelState, bool)

// VPNProvider publishes active tunnel telemetry into NetworkSnapshot.
type VPNProvider struct {
	probe      TunnelProbe
	localProbe func() (VPNTunnelState, bool)
	ttl        time.Duration
	timeout    time.Duration

	mu         sync.RWMutex
	state      VPNTunnelState
	lastUpdate time.Time
	window24h  vpnTrafficWindow
}

// NewVPNProvider returns a provider backed by an optional platform TunnelProbe with local userspace awg fallback.
func NewVPNProvider(probe TunnelProbe) *VPNProvider {
	return &VPNProvider{
		probe:      probe,
		localProbe: detectUserspaceAWGTunnel,
		ttl:        defaultVPNRefreshTTL,
		timeout:    defaultVPNTimeout,
	}
}

// ID returns the telemetry identifier for this provider.
func (p *VPNProvider) ID() string { return "vpn" }

// Provide fills NetworkSnapshot VPN fields from cache, refreshing when stale.
func (p *VPNProvider) Provide(ctx context.Context, s *Snapshot) {
	p.mu.RLock()
	stale := time.Since(p.lastUpdate) >= p.ttl
	state := p.state
	p.mu.RUnlock()

	if stale {
		if fresh, ok := p.refresh(ctx); ok {
			state = fresh
		}
	}

	p.mu.RLock()
	rx24h, tx24h := p.window24h.Sum24h(time.Now())
	p.mu.RUnlock()

	s.Network.VPNActive = state.Active
	s.Network.VPNProtocol = state.Protocol
	s.Network.VPNEndpoint = state.Endpoint
	s.Network.VPNIface = state.Iface
	s.Network.VPNHandshakeAge = state.HandshakeAge
	s.Network.VPNRxBytes = state.RxBytes
	s.Network.VPNTxBytes = state.TxBytes
	s.Network.VPNRx24hBytes = rx24h
	s.Network.VPNTx24hBytes = tx24h
}

func (p *VPNProvider) refresh(parent context.Context) (VPNTunnelState, bool) {
	if parent == nil {
		parent = context.Background()
	}

	var state VPNTunnelState
	probeOK := false
	if p.probe != nil {
		ctx, cancel := context.WithTimeout(parent, p.timeout)
		st, ok := p.probe(ctx)
		cancel()
		if ok {
			probeOK = true
			state = st
		}
	}

	// Always probe local userspace awg* interface if no platform tunnel is active,
	// including when probe is nil (e.g. OpenWrt) or temporarily unavailable.
	if !state.Active && p.localProbe != nil {
		if localState, ok := p.localProbe(); ok {
			state = localState
			probeOK = true
		}
	}

	if !probeOK {
		return VPNTunnelState{}, false
	}

	now := time.Now()
	p.mu.Lock()
	p.state = state
	p.lastUpdate = now
	if state.Active {
		p.window24h.Observe(now, state.Iface, state.RxBytes, state.TxBytes)
	}
	p.mu.Unlock()

	return state, true
}

func detectUserspaceAWGTunnel() (VPNTunnelState, bool) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return VPNTunnelState{}, false
	}
	for i := range ifaces {
		name := ifaces[i].Name
		if strings.HasPrefix(name, "awg") && (ifaces[i].Flags&net.FlagUp) != 0 {
			rx, tx := readSysNetCounters(name)
			ep, hsAge := probeUserspaceUAPI(name)
			if ep == "" {
				ep = name
			}
			return VPNTunnelState{
				Active:       true,
				Protocol:     "AmneziaWG",
				Endpoint:     ep,
				Iface:        name,
				HandshakeAge: hsAge,
				RxBytes:      rx,
				TxBytes:      tx,
			}, true
		}
	}
	return VPNTunnelState{Active: false}, true
}

func probeUserspaceUAPI(iface string) (endpoint string, hsAge time.Duration) {
	sockPath := fmt.Sprintf("/var/run/amneziawg/%s.sock", iface)
	conn, err := net.DialTimeout("unix", sockPath, 300*time.Millisecond)
	if err != nil {
		return "", 0
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(400 * time.Millisecond))
	if _, err := io.WriteString(conn, "get=1\n\n"); err != nil {
		return "", 0
	}
	var lastHS int64
	sc := bufio.NewScanner(conn)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			break
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch k {
		case "endpoint":
			endpoint = v
		case "last_handshake_time_sec":
			if parsed, pErr := strconv.ParseInt(v, 10, 64); pErr == nil && parsed > lastHS {
				lastHS = parsed
			}
		}
	}
	if lastHS > 0 {
		hsAge = NormalizeHandshakeAge64(lastHS)
	}
	return endpoint, hsAge
}

func readSysNetCounters(iface string) (rx, tx uint64) {
	rx = readUint64File(fmt.Sprintf("/sys/class/net/%s/statistics/rx_bytes", iface))
	tx = readUint64File(fmt.Sprintf("/sys/class/net/%s/statistics/tx_bytes", iface))
	return rx, tx
}

func readUint64File(path string) uint64 {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	v, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	if err != nil {
		return 0
	}
	return v
}

// NormalizeHandshakeAge normalizes relative seconds (e.g. 79) and Unix epoch timestamps (> 1e9).
func NormalizeHandshakeAge(raw int) time.Duration {
	return NormalizeHandshakeAge64(int64(raw))
}

// NormalizeHandshakeAge64 is the 64-bit safe version avoiding int32 truncation on 32-bit MIPS.
func NormalizeHandshakeAge64(raw int64) time.Duration {
	if raw <= 0 {
		return 0
	}
	if raw >= 1_000_000_000 {
		d := time.Since(time.Unix(raw, 0))
		if d < 0 {
			return 0
		}
		return d
	}
	return time.Duration(raw) * time.Second
}
