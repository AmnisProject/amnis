// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/devices"
	"github.com/AmnisProject/amnis/internal/core/dns"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/core/setup"
	"github.com/AmnisProject/amnis/internal/core/supervisor"
	"github.com/AmnisProject/amnis/internal/core/telemetry"
	"github.com/AmnisProject/amnis/internal/core/ulm"
	"github.com/AmnisProject/amnis/internal/core/vpn"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
	"github.com/AmnisProject/amnis/internal/platform/updater"
)

const defaultPIDFile = "/var/run/amnis.pid"

// Deps supplies all runtime services exposed by the Control API.
type Deps struct {
	ConfigMgr        *config.Manager
	Hub              *telemetry.Hub
	ULMCoord         *ulm.Coordinator
	ULMFetcher       ulm.StreamFetcher
	DevTracker       *devices.Tracker
	DNSBridge        *dns.AmnisDNSBridge
	VPNStore         *vpn.Store
	Platform         PlatformController
	NetMgr           netstack.Manager
	SetupSvc         *setup.Service
	Updater          *updater.Service
	StaticHandler    http.Handler
	ServiceAction    func(ctx context.Context, action string) error
	IsPaused         func() bool
	FailoverState    func() *vpn.FailoverState
	RouteIfaces      func() map[uint32]string
	OnSetupDone      func()
	CustomListPath   string
	CustomBypassPath string
	QueryLogPath     string
	PIDFile          string
	Version          string
	BindAddrOverride string
	SetupMode        bool
	Log              *logger.Logger
}

// Server serves the LAN-only Control API and embedded WebUI as a non-critical supervisor payload.
type Server struct {
	mu       sync.RWMutex
	status   supervisor.ServiceStatus
	deps     Deps
	log      *logger.Logger
	auth     *AuthManager
	limiter  *rateLimiter
	broker   *SSEBroker
	httpSrv  *http.Server
	listener net.Listener
	addr     string
}

// NewServer constructs a Control API server with zero open sockets until Start is called.
func NewServer(deps *Deps) *Server {
	var cfg Deps
	if deps != nil {
		cfg = *deps
	}
	if cfg.Log == nil {
		cfg.Log = logger.NewDiscard()
	}
	paths := platform.DefaultPaths()
	if cfg.CustomListPath == "" {
		cfg.CustomListPath = paths.CustomDomainsFile
	}
	if cfg.CustomBypassPath == "" {
		cfg.CustomBypassPath = paths.CustomBypassFile
	}
	if cfg.PIDFile == "" {
		cfg.PIDFile = defaultPIDFile
	}
	if cfg.Version == "" {
		cfg.Version = "dev"
	}
	return &Server{
		status:  supervisor.StatusInactive,
		deps:    cfg,
		log:     cfg.Log.WithComponent("control-api"),
		auth:    NewAuthManager(),
		limiter: newRateLimiter(),
		broker:  newHydratedBroker(&cfg, paths.QueryLogFile),
	}
}

// Auth returns the server's AuthManager (used by Dual Wizard to issue one-time setup tokens).
func (s *Server) Auth() *AuthManager { return s.auth }

// Broker returns the SSEBroker so the daemon can attach dnsBridge.SetEventSink(srv.Broker().PublishDNS).
func (s *Server) Broker() *SSEBroker { return s.broker }

// ListenAddr returns the actual bound host:port after Start.
func (s *Server) ListenAddr() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.addr
}

// ID implements supervisor.Payload.
func (s *Server) ID() string { return "control-api" }

// Name implements supervisor.Payload.
func (s *Server) Name() string { return "Amnis Control API & WebUI" }

// Status implements supervisor.Payload.
func (s *Server) Status() supervisor.ServiceStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.status
}

// IsCritical returns false so a WebUI bind error never brings down DNS/VPN data plane.
func (s *Server) IsCritical() bool { return false }

// PreStart validates the LAN bind address before Start.
func (s *Server) PreStart(_ context.Context) error { return nil }

// Start binds the LAN-only TCP listener and starts serving HTTP requests.
func (s *Server) Start(ctx context.Context) error {
	s.mu.Lock()
	if s.status == supervisor.StatusRunning {
		s.mu.Unlock()
		return nil
	}

	addr := s.deps.BindAddrOverride
	if addr == "" {
		var bridge string
		port := config.DefaultWebUIPort
		if s.deps.ConfigMgr != nil {
			if cfg := s.deps.ConfigMgr.Get(); cfg != nil {
				bridge = cfg.WebUI.BindInterface
				if bridge == "" {
					bridge = cfg.Network.AnchorInterface
				}
				port = cfg.WebUI.EffectivePort()
			}
		}
		var err error
		addr, err = ResolveLANBindAddr(bridge, port)
		if err != nil {
			s.mu.Unlock()
			return fmt.Errorf("api: resolve LAN bind addr: %w", err)
		}
	}

	ln, err := listenLAN(ctx, addr, s.deps.SetupMode)
	if err != nil {
		s.mu.Unlock()
		return fmt.Errorf("api: listen on %s: %w", addr, err)
	}

	srv := &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	s.listener = ln
	s.httpSrv = srv
	s.addr = ln.Addr().String()
	s.status = supervisor.StatusRunning
	s.mu.Unlock()

	s.log.Info("control API listener started",
		slog.String(logger.KeyOp, logger.OpStateChange),
		slog.String(logger.KeyEndpoint, s.addr))

	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.log.Error("control API server exited with error", slog.Any(logger.KeyError, err))
		}
	}()
	return nil
}

// Stop gracefully shuts down the HTTP server.
func (s *Server) Stop(ctx context.Context) error {
	s.mu.Lock()
	srv := s.httpSrv
	s.httpSrv = nil
	s.listener = nil
	s.status = supervisor.StatusInactive
	s.mu.Unlock()

	if srv == nil {
		return nil
	}
	shutCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return srv.Shutdown(shutCtx)
}

// Probe reports health of the Control API listener.
func (s *Server) Probe(_ context.Context) error {
	if s.Status() != supervisor.StatusRunning {
		return errors.New("api: control server not running")
	}
	return nil
}

// listenLAN binds tcp4 addr; in SetupMode it automatically falls back to the next
// free port on the same LAN IP if the default port is already occupied by a running daemon.
func listenLAN(ctx context.Context, addr string, setupMode bool) (net.Listener, error) {
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp4", addr)
	if err == nil || !setupMode || !errors.Is(err, syscall.EADDRINUSE) {
		return ln, err
	}
	host, portStr, splitErr := net.SplitHostPort(addr)
	if splitErr != nil {
		return nil, err
	}
	basePort, convErr := strconv.Atoi(portStr)
	if convErr != nil || basePort <= 0 {
		return nil, err
	}
	for offset := 1; offset <= 10; offset++ {
		if basePort+offset > 65535 {
			break
		}
		candidate := net.JoinHostPort(host, strconv.Itoa(basePort+offset))
		if alt, altErr := lc.Listen(ctx, "tcp4", candidate); altErr == nil {
			return alt, nil
		}
	}
	return lc.Listen(ctx, "tcp4", net.JoinHostPort(host, "0"))
}
