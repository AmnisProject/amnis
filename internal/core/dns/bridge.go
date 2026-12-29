// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package dns

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"runtime"
	"strings"
	"sync"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/supervisor"
	"github.com/AmnisProject/amnis/internal/core/ulm"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

const defaultLocalUpstream = "127.0.0.1:53"

// ULMResolver defines the interface for domain matching logic.
type ULMResolver interface {
	GetActiveEngine() ulm.Engine
}

// IPSetController defines the interface for kernel-level IPSet injection.
type IPSetController interface {
	Add(ctx context.Context, name, entry string) error
	AddBatch(ctx context.Context, name string, entries []string) error
}

// AmnisDNSBridge implements a bounded UDP and TCP DNS snooping micro-proxy.
type AmnisDNSBridge struct {
	mu     sync.RWMutex
	status supervisor.ServiceStatus
	l      *logger.Logger
	qlog   *logger.Logger

	ulm         ULMResolver
	ipset       IPSetController
	devResolver DevicePolicyResolver
	stats       *dnsCounters
	clientStats *clientStatsTracker
	ipsetName   string
	workers     int

	ctx    context.Context
	cancel context.CancelFunc

	listenAddr             string
	listenPort             int
	upstreamAddr           string
	disableIPv6            bool
	allowPlaintextFallback bool
	builtInDoH             bool
	dohClient              *DoHClient
	splitZones             *SplitZoneRouter

	conn        *net.UDPConn
	tcpListener *net.TCPListener
	tcpSem      chan struct{}
	stopChan    chan struct{}
	wg          sync.WaitGroup
}

// NewAmnisDNSBridge creates a new DNS interceptor with platform-tuned defaults.
func NewAmnisDNSBridge(u ULMResolver, ipset IPSetController, l *logger.Logger) *AmnisDNSBridge {
	workers := 32
	if runtime.GOARCH == "mipsle" {
		workers = 12
	}
	return &AmnisDNSBridge{
		l:            l.WithComponent("dns-bridge"),
		qlog:         l.WithComponent("dns-query"),
		ulm:          u,
		ipset:        ipset,
		stats:        &dnsCounters{},
		clientStats:  newClientStatsTracker(),
		ipsetName:    config.DefaultIPSetName,
		workers:      workers,
		listenAddr:   fmt.Sprintf("127.0.0.1:%d", config.DefaultListenPort),
		listenPort:   config.DefaultListenPort,
		upstreamAddr: defaultLocalUpstream,
		status:       supervisor.StatusInactive,
	}
}

// SetListenPort configures the local bind port before Start.
func (b *AmnisDNSBridge) SetListenPort(port int) {
	if port < 0 || port > 65535 {
		return
	}
	b.mu.Lock()
	b.listenPort = port
	b.listenAddr = fmt.Sprintf("127.0.0.1:%d", port)
	b.mu.Unlock()
}

// SetUpstreamAddr configures a custom upstream DNS resolver (e.g. 192.168.1.53:53).
func (b *AmnisDNSBridge) SetUpstreamAddr(addr string) {
	trimmed := strings.TrimSpace(addr)
	if trimmed == "" {
		return
	}
	if _, _, err := net.SplitHostPort(trimmed); err != nil {
		trimmed = net.JoinHostPort(trimmed, "53")
	}
	b.mu.Lock()
	b.upstreamAddr = trimmed
	b.mu.Unlock()
}

// SetDisableIPv6 configures whether AAAA queries are answered with an empty NOERROR reply.
func (b *AmnisDNSBridge) SetDisableIPv6(disable bool) {
	b.mu.Lock()
	b.disableIPv6 = disable
	b.mu.Unlock()
}

// SetAllowPlaintextFallback toggles last-resort relay to 1.1.1.1:53 when local upstreams fail.
func (b *AmnisDNSBridge) SetAllowPlaintextFallback(allow bool) {
	b.mu.Lock()
	b.allowPlaintextFallback = allow
	b.mu.Unlock()
}

// ListenAddr returns the active bound listen address.
func (b *AmnisDNSBridge) ListenAddr() string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.listenAddr
}

// ID returns the unique identifier for the DNS payload.
func (b *AmnisDNSBridge) ID() string { return "dns-bridge" }

// Name returns the human-readable name of the DNS interceptor.
func (b *AmnisDNSBridge) Name() string { return "Amnis DNS Interceptor" }

// Status returns the current lifecycle state of the bridge.
func (b *AmnisDNSBridge) Status() supervisor.ServiceStatus {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.status
}

// IsCritical returns true as DNS interception is vital for smart routing.
func (b *AmnisDNSBridge) IsCritical() bool { return true }

// PreStart is a no-op hook before activation.
func (b *AmnisDNSBridge) PreStart(_ context.Context) error { return nil }

// Start binds UDP and TCP listeners and launches the bounded worker pool.
func (b *AmnisDNSBridge) Start(ctx context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.status == supervisor.StatusRunning {
		return nil
	}

	udpAddr, err := net.ResolveUDPAddr("udp", b.listenAddr)
	if err != nil {
		return fmt.Errorf("dns: invalid listen addr: %w", err)
	}
	udpConn, err := net.ListenUDP("udp", udpAddr)
	if err != nil {
		return fmt.Errorf("dns: udp bind failed: %w", err)
	}

	readBuf := 4 * 1024 * 1024
	if runtime.GOARCH == "mipsle" {
		readBuf = 512 * 1024
	}
	_ = udpConn.SetReadBuffer(readBuf)

	boundAddr := udpConn.LocalAddr().(*net.UDPAddr)
	tcpLn, err := net.ListenTCP("tcp", &net.TCPAddr{IP: boundAddr.IP, Port: boundAddr.Port})
	if err != nil {
		_ = udpConn.Close()
		return fmt.Errorf("dns: tcp bind failed: %w", err)
	}

	b.ctx, b.cancel = context.WithCancel(ctx)
	b.conn, b.tcpListener = udpConn, tcpLn
	b.listenPort, b.listenAddr = boundAddr.Port, boundAddr.String()
	b.stopChan = make(chan struct{})
	b.tcpSem = make(chan struct{}, b.workers)
	b.status = supervisor.StatusRunning

	b.l.Info("DNS bridge activated",
		slog.String(logger.KeyOp, logger.OpStateChange),
		slog.String("addr", b.listenAddr))

	stopCh := b.stopChan
	for i := 0; i < b.workers; i++ {
		b.wg.Add(1)
		go b.worker(i, stopCh)
	}
	b.wg.Add(1)
	go b.tcpAcceptLoop(stopCh)
	return nil
}

// Stop idempotently shuts down all UDP/TCP listeners and waits for workers to exit.
func (b *AmnisDNSBridge) Stop(_ context.Context) error {
	b.mu.Lock()
	if b.status == supervisor.StatusInactive && b.stopChan == nil {
		b.mu.Unlock()
		return nil
	}
	b.status = supervisor.StatusInactive
	stopCh, cancel, udpConn, tcpLn := b.stopChan, b.cancel, b.conn, b.tcpListener
	b.stopChan, b.cancel, b.conn, b.tcpListener = nil, nil, nil, nil
	b.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if stopCh != nil {
		close(stopCh)
	}
	if udpConn != nil {
		_ = udpConn.Close()
	}
	if tcpLn != nil {
		_ = tcpLn.Close()
	}

	b.l.Warn("DNS bridge stopping", slog.String(logger.KeyOp, logger.OpStateChange))
	b.wg.Wait()
	return nil
}

// Probe verifies that the DNS bridge is actively running and bound.
func (b *AmnisDNSBridge) Probe(_ context.Context) error {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.status != supervisor.StatusRunning || b.conn == nil {
		return fmt.Errorf("dns: service not running (status: %s)", b.status)
	}
	return nil
}
