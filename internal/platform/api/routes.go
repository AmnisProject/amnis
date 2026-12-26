// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"fmt"
	"net"
	"net/http"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/setup"
)

// Handler builds the full HTTP router with security headers, CSRF, auth, API routes, and SPA fallback.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Auth & Dual Setup
	mux.HandleFunc("GET /api/v1/auth/me", s.handleAuthMe)
	mux.HandleFunc("POST /api/v1/auth/login", s.handleAuthLogin)
	mux.HandleFunc("POST /api/v1/auth/logout", s.handleAuthLogout)
	mux.HandleFunc("POST /api/v1/auth/password", s.requireAuth(false, s.handleAuthPassword))

	mux.HandleFunc("POST /api/v1/setup/claim", s.handleSetupClaim)
	mux.HandleFunc("GET /api/v1/setup/audit", s.requireAuth(true, s.handleSetupAudit))
	mux.HandleFunc("POST /api/v1/setup/validate-vpn", s.requireAuth(true, s.handleSetupValidateVPN))
	mux.HandleFunc("POST /api/v1/setup/apply", s.requireAuth(true, s.handleSetupApply))

	// Dashboard & Service
	mux.HandleFunc("GET /api/v1/status", s.requireAuth(false, s.handleStatus))
	mux.HandleFunc("GET /api/v1/metrics/history", s.requireAuth(false, s.handleMetricsHistory))
	mux.HandleFunc("POST /api/v1/service/{action}", s.requireAuth(false, s.handleServiceAction))

	// Live DNS Inspector & DNS Settings
	mux.HandleFunc("GET /api/v1/dns/recent", s.requireAuth(false, s.handleDNSRecent))
	mux.HandleFunc("GET /api/v1/dns/stream", s.requireAuth(false, s.handleDNSStream))
	mux.HandleFunc("GET /api/v1/dns/config", s.requireAuth(false, s.handleDNSConfigGet))
	mux.HandleFunc("PUT /api/v1/dns/config", s.requireAuth(false, s.handleDNSConfigPut))

	// ULM & Lists
	mux.HandleFunc("GET /api/v1/ulm/catalog", s.requireAuth(false, s.handleULMCatalog))
	mux.HandleFunc("PUT /api/v1/ulm/providers", s.requireAuth(false, s.handleULMProvidersPut))
	mux.HandleFunc("POST /api/v1/ulm/custom", s.requireAuth(false, s.handleULMCustomAdd))
	mux.HandleFunc("DELETE /api/v1/ulm/custom", s.requireAuth(false, s.handleULMCustomDelete))
	mux.HandleFunc("POST /api/v1/ulm/update", s.requireAuth(false, s.handleULMUpdate))
	mux.HandleFunc("POST /api/v1/ulm/lists/preview", s.requireAuth(false, s.handleULMListPreview))
	mux.HandleFunc("POST /api/v1/ulm/lists", s.requireAuth(false, s.handleULMListCreate))
	mux.HandleFunc("GET /api/v1/ulm/lists/{id}", s.requireAuth(false, s.handleULMListGet))
	mux.HandleFunc("PUT /api/v1/ulm/lists/{id}", s.requireAuth(false, s.handleULMListUpdate))
	mux.HandleFunc("DELETE /api/v1/ulm/lists/{id}", s.requireAuth(false, s.handleULMListDelete))

	// Per-Device Policies & Site-to-Site Subnets
	mux.HandleFunc("GET /api/v1/devices", s.requireAuth(false, s.handleDevicesList))
	mux.HandleFunc("PUT /api/v1/devices/{mac}", s.requireAuth(false, s.handleDeviceSet))
	mux.HandleFunc("GET /api/v1/network/subnets", s.requireAuth(false, s.handleSubnetsGet))
	mux.HandleFunc("PUT /api/v1/network/subnets", s.requireAuth(false, s.handleSubnetsPut))

	// VPN, Relay & Auto-Failover
	mux.HandleFunc("GET /api/v1/vpn/profiles", s.requireAuth(false, s.handleVPNProfilesList))
	mux.HandleFunc("POST /api/v1/vpn/profiles", s.requireAuth(false, s.handleVPNProfileImport))
	mux.HandleFunc("DELETE /api/v1/vpn/profiles/{name}", s.requireAuth(false, s.handleVPNProfileDelete))
	mux.HandleFunc("PUT /api/v1/vpn/active", s.requireAuth(false, s.handleVPNActivePut))
	mux.HandleFunc("POST /api/v1/vpn/ping", s.requireAuth(false, s.handleVPNPing))
	mux.HandleFunc("GET /api/v1/vpn/failover", s.requireAuth(false, s.handleVPNFailoverGet))
	mux.HandleFunc("PUT /api/v1/vpn/failover", s.requireAuth(false, s.handleVPNFailoverPut))

	// Diagnostics, System & OTA Updates
	mux.HandleFunc("GET /api/v1/diagnostics/doctor", s.requireAuth(false, s.handleDiagnosticsDoctor))
	mux.HandleFunc("POST /api/v1/diagnostics/probe", s.requireAuth(false, s.handleDiagnosticsProbe))
	mux.HandleFunc("GET /api/v1/diagnostics/collect", s.requireAuth(false, s.handleDiagnosticsCollect))
	mux.HandleFunc("GET /api/v1/system/info", s.requireAuth(false, s.handleSystemInfo))
	mux.HandleFunc("GET /api/v1/system/logs", s.requireAuth(false, s.handleSystemLogs))
	mux.HandleFunc("GET /api/v1/update/check", s.requireAuth(false, s.handleUpdateCheck))
	mux.HandleFunc("POST /api/v1/update/apply", s.requireAuth(false, s.handleUpdateApply))

	if s.deps.StaticHandler != nil {
		mux.Handle("/", s.deps.StaticHandler)
	}
	return s.withHostGuard(withSecurityHeaders(withCSRFGuard(mux)))
}

// ResolveLANBindAddr resolves the first private IPv4 address on the given bridge interface,
// falling back to 127.0.0.1 and never binding 0.0.0.0.
func ResolveLANBindAddr(bridge string, port int) (string, error) {
	if port <= 0 || port > 65535 {
		port = config.DefaultWebUIPort
	}
	ifaceName := setup.NormalizeBridgeName(bridge)
	if iface, err := net.InterfaceByName(ifaceName); err == nil {
		if addrs, aErr := iface.Addrs(); aErr == nil {
			for _, a := range addrs {
				ipNet, ok := a.(*net.IPNet)
				if !ok {
					continue
				}
				ip4 := ipNet.IP.To4()
				if ip4 != nil && (ip4.IsPrivate() || ip4.IsLoopback()) {
					return fmt.Sprintf("%s:%d", ip4.String(), port), nil
				}
			}
		}
	}
	return fmt.Sprintf("127.0.0.1:%d", port), nil
}
