// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/devices"
	"github.com/AmnisProject/amnis/internal/core/diag"
	"github.com/AmnisProject/amnis/internal/core/ulm"
)

func (s *Server) handleStatus(w http.ResponseWriter, _ *http.Request) {
	paused := false
	if s.deps.IsPaused != nil {
		paused = s.deps.IsPaused()
	}
	var snap any
	if s.deps.Hub != nil {
		snap = s.deps.Hub.Latest()
	}
	var cfgSummary map[string]any
	if s.deps.ConfigMgr != nil {
		if cfg := s.deps.ConfigMgr.Get(); cfg != nil {
			cfgSummary = map[string]any{
				"anchor_interface": cfg.Network.AnchorInterface,
				"disable_ipv6":     cfg.Network.DisableIPv6,
				"block_quic":       cfg.Network.BlockQUIC,
				"force_doh":        cfg.DNS.ForceDoH,
				"local_upstream":   cfg.DNS.LocalUpstream,
				"providers_count":  len(cfg.ULM.Providers),
				"devices_count":    len(cfg.Devices),
				"connections":      cfg.Connections,
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"version":  s.deps.Version,
		"paused":   paused,
		"snapshot": snap,
		"config":   cfgSummary,
	})
}

func (s *Server) handleMetricsHistory(w http.ResponseWriter, _ *http.Request) {
	if s.deps.Hub == nil {
		writeJSON(w, http.StatusOK, map[string]any{"points": []any{}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"points": s.deps.Hub.History()})
}

func (s *Server) handleServiceAction(w http.ResponseWriter, r *http.Request) {
	action := strings.ToLower(strings.TrimSpace(r.PathValue("action")))
	switch action {
	case "pause", "resume", "restart":
	default:
		writeError(w, http.StatusBadRequest, "unsupported service action (expected pause|resume|restart)")
		return
	}
	if s.deps.ServiceAction == nil {
		writeError(w, http.StatusServiceUnavailable, "service control unavailable")
		return
	}
	// Reply before triggering S96amnis restart (which terminates this process) so the browser receives 200 OK.
	writeJSON(w, http.StatusOK, map[string]any{jsonKeyStatus: jsonStatusOK, "action": action, "restarting": true})
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	actionFn := s.deps.ServiceAction
	go func() {
		time.Sleep(350 * time.Millisecond)
		rCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := actionFn(rCtx, action); err != nil && s.log != nil {
			s.log.Error("service action failed", "action", action, "error", err)
		}
	}()
}

func (s *Server) handleDevicesList(w http.ResponseWriter, r *http.Request) {
	if s.deps.DevTracker == nil {
		writeJSON(w, http.StatusOK, devices.PolicySnapshot{Devices: []devices.DeviceInfo{}})
		return
	}
	var policies []config.DevicePolicy
	if s.deps.ConfigMgr != nil {
		if cfg := s.deps.ConfigMgr.Get(); cfg != nil {
			policies = cfg.Devices
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	_, _ = s.deps.DevTracker.Refresh(ctx, policies)
	writeJSON(w, http.StatusOK, s.deps.DevTracker.Snapshot())
}

func (s *Server) handleDeviceSet(w http.ResponseWriter, r *http.Request) {
	if s.deps.ConfigMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "config manager unavailable")
		return
	}
	normMAC, err := config.NormalizeMAC(r.PathValue("mac"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var req struct {
		Mode    string `json:"mode"`
		RouteID uint32 `json:"route_id"`
		Name    string `json:"name"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	mode, ok := devices.NormalizeMode(strings.ToLower(strings.TrimSpace(req.Mode)))
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid mode (expected split|full_vpn|direct)")
		return
	}
	if mode == config.DeviceModeFullVPN && req.RouteID == 0 {
		req.RouteID = 1
	}

	if err := s.deps.ConfigMgr.Update(func(c *config.AmnisConfig) error {
		kept := make([]config.DevicePolicy, 0, len(c.Devices)+1)
		for _, d := range c.Devices {
			if existing, nErr := config.NormalizeMAC(d.MAC); nErr == nil && existing == normMAC {
				continue
			}
			kept = append(kept, d)
		}
		if mode != config.DeviceModeSplit {
			pol := config.DevicePolicy{
				MAC:  normMAC,
				Name: strings.TrimSpace(req.Name),
				Mode: mode,
			}
			if mode == config.DeviceModeFullVPN {
				pol.RouteID = req.RouteID
			}
			kept = append(kept, pol)
		}
		c.Devices = kept
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if s.deps.DevTracker != nil {
		_ = s.deps.DevTracker.SyncKernel(r.Context(), s.deps.ConfigMgr.Get().Devices)
	}
	writeJSON(w, http.StatusOK, map[string]any{jsonKeyStatus: jsonStatusOK, "mac": normMAC, "mode": mode})
}

func (s *Server) handleDiagnosticsDoctor(w http.ResponseWriter, r *http.Request) {
	var cfg *config.AmnisConfig
	if s.deps.ConfigMgr != nil {
		cfg = s.deps.ConfigMgr.Get()
	}
	report := diag.RunDoctor(r.Context(), cfg, s.deps.PIDFile)
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleDiagnosticsProbe(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Domain string `json:"domain"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var cfg *config.AmnisConfig
	if s.deps.ConfigMgr != nil {
		cfg = s.deps.ConfigMgr.Get()
	}
	var (
		matchFn     func(string) (ulm.RouteID, bool)
		matchedList string
	)
	if s.deps.ULMCoord != nil {
		matchFn = func(d string) (ulm.RouteID, bool) {
			id, src, ok := s.deps.ULMCoord.MatchDomainSource(d)
			if ok {
				matchedList = src
			}
			return id, ok
		}
	}
	var listFn func(context.Context, string) ([]string, error)
	if s.deps.NetMgr != nil {
		listFn = s.deps.NetMgr.IPSet().List
	}
	res := diag.TraceDomain(r.Context(), cfg, req.Domain, matchFn, listFn)
	res.ListName = matchedList
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDiagnosticsCollect(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", `attachment; filename="amnis-diag-dump.tar.gz"`)
	w.Header().Set("Cache-Control", "no-store")
	if err := diag.WriteSanitizedArchive(r.Context(), w, s.log); err != nil {
		s.log.Warn("collect stream failed", "error", err)
	}
}
