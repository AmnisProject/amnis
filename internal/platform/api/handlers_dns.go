// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/setup"
)

func (s *Server) handleDNSConfigGet(w http.ResponseWriter, _ *http.Request) {
	if s.deps.ConfigMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "config manager unavailable")
		return
	}
	cfg := s.deps.ConfigMgr.Get()
	if cfg == nil {
		cfg = config.Default()
	}
	splitZones := cfg.DNS.SplitZones
	if splitZones == nil {
		splitZones = []config.SplitDNSZone{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"disable_ipv6":             cfg.Network.DisableIPv6,
		"block_quic":               cfg.Network.BlockQUIC,
		"force_doh":                cfg.DNS.ForceDoH,
		"builtin_doh":              cfg.DNS.BuiltInDoH,
		"allow_plaintext_fallback": cfg.DNS.AllowPlaintextFallback,
		"local_upstream":           cfg.DNS.LocalUpstream,
		"listen_port":              cfg.DNS.ListenPort,
		"upstreams":                cfg.DNS.Upstreams,
		"split_zones":              splitZones,
		"default_upstreams":        config.DefaultDoHUpstreams(),
	})
}

func (s *Server) handleDNSConfigPut(w http.ResponseWriter, r *http.Request) {
	if s.deps.ConfigMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "config manager unavailable")
		return
	}
	var req struct {
		DisableIPv6            bool                  `json:"disable_ipv6"`
		BlockQUIC              bool                  `json:"block_quic"`
		ForceDoH               bool                  `json:"force_doh"`
		BuiltInDoH             *bool                 `json:"builtin_doh,omitempty"`
		AllowPlaintextFallback bool                  `json:"allow_plaintext_fallback"`
		LocalUpstream          string                `json:"local_upstream"`
		Upstreams              []config.DoHServer    `json:"upstreams"`
		SplitZones             []config.SplitDNSZone `json:"split_zones,omitempty"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	localUp := strings.TrimSpace(req.LocalUpstream)
	if localUp != "" && !setup.IsValidHostOrHostPort(localUp) {
		writeError(w, http.StatusBadRequest, "invalid local_upstream (expected IP or IP:port)")
		return
	}

	cleaned, err := parseDoHUpstreams(req.Upstreams, req.ForceDoH)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var cleanedZones []config.SplitDNSZone
	if req.SplitZones != nil {
		cleanedZones = make([]config.SplitDNSZone, 0, len(req.SplitZones))
		seenZones := make(map[string]struct{}, len(req.SplitZones))
		for _, z := range req.SplitZones {
			norm, err := config.NormalizeSplitDNSZone(z)
			if err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			if _, dup := seenZones[norm.Domain]; dup {
				writeError(w, http.StatusBadRequest, "duplicate split_dns zone: "+norm.Domain)
				return
			}
			seenZones[norm.Domain] = struct{}{}
			cleanedZones = append(cleanedZones, norm)
		}
	}

	var activeBuiltInDoH bool
	var activeZones []config.SplitDNSZone
	if err := s.deps.ConfigMgr.Update(func(c *config.AmnisConfig) error {
		c.Network.DisableIPv6 = req.DisableIPv6
		c.Network.BlockQUIC = req.BlockQUIC
		c.DNS.ForceDoH = req.ForceDoH
		if req.BuiltInDoH != nil {
			c.DNS.BuiltInDoH = *req.BuiltInDoH
		}
		c.DNS.AllowPlaintextFallback = req.AllowPlaintextFallback
		c.DNS.LocalUpstream = localUp
		c.DNS.Upstreams = cleaned
		if req.SplitZones != nil {
			c.DNS.SplitZones = cleanedZones
		}
		activeBuiltInDoH = c.DNS.BuiltInDoH
		activeZones = c.DNS.SplitZones
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Hot-apply runtime DNS bridge & firewall QUIC guard immediately without restarting the daemon.
	if s.deps.NetMgr != nil {
		_ = s.deps.NetMgr.Firewall().SetBlockQUIC(r.Context(), req.BlockQUIC)
	}
	if s.deps.DNSBridge != nil {
		s.deps.DNSBridge.SetDisableIPv6(req.DisableIPv6)
		s.deps.DNSBridge.SetAllowPlaintextFallback(req.AllowPlaintextFallback)
		if localUp != "" {
			s.deps.DNSBridge.SetUpstreamAddr(localUp)
		} else {
			s.deps.DNSBridge.SetUpstreamAddr("127.0.0.1:53")
		}
		s.deps.DNSBridge.SetBuiltInDoH(activeBuiltInDoH, cleaned)
		s.deps.DNSBridge.SetSplitZones(activeZones)
	}

	if s.deps.Platform != nil {
		pCtx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		urls := make([]string, 0, len(cleaned))
		for _, u := range cleaned {
			urls = append(urls, u.URL)
		}
		s.deps.Platform.ApplyDNSPlatformSettings(pCtx, req.DisableIPv6, req.ForceDoH, localUp, urls)
		cancel()
	}

	writeJSON(w, http.StatusOK, map[string]string{jsonKeyStatus: jsonStatusOK})
}

func parseDoHUpstreams(raw []config.DoHServer, forceDoH bool) ([]config.DoHServer, error) {
	cleaned := make([]config.DoHServer, 0, len(raw))
	for _, u := range raw {
		rawURL := strings.TrimSpace(u.URL)
		if rawURL == "" {
			continue
		}
		parsed, err := url.Parse(rawURL)
		if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
			return nil, fmt.Errorf("invalid DoH upstream URL (expected https://...): %s", rawURL)
		}
		h := strings.ToLower(strings.TrimSpace(parsed.Hostname()))
		if h == "" || h == "localhost" || strings.HasSuffix(h, ".localhost") {
			return nil, fmt.Errorf("loopback DoH upstream host is not allowed: %s", rawURL)
		}
		if ip := net.ParseIP(h); ip != nil && (ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified()) {
			return nil, fmt.Errorf("loopback or link-local DoH upstream IP is not allowed: %s", rawURL)
		}
		name := strings.TrimSpace(u.Name)
		if name == "" {
			name = parsed.Hostname()
		}
		cleaned = append(cleaned, config.DoHServer{Name: name, Host: parsed.Hostname(), URL: rawURL})
	}
	if forceDoH && len(cleaned) == 0 {
		cleaned = config.DefaultDoHUpstreams()
	}
	return cleaned, nil
}
