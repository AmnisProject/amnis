// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/setup"
	"github.com/AmnisProject/amnis/internal/platform/atomicfs"
	"github.com/AmnisProject/amnis/pkg/parsers"
)

type vpnProfileView struct {
	Name      string             `json:"name"`
	Endpoint  string             `json:"endpoint"`
	Source    string             `json:"source"` // "store" | "system"
	Backend   string             `json:"backend,omitempty"`
	Active    bool               `json:"active"`
	RouteID   uint32             `json:"route_id,omitempty"`
	RelayHost string             `json:"relay_host,omitempty"`
	RelayPort uint16             `json:"relay_port,omitempty"`
	RelayOn   bool               `json:"relay_enabled,omitempty"`
	Details   *vpnProfileDetails `json:"details,omitempty"`
}

func (s *Server) handleVPNProfilesList(w http.ResponseWriter, r *http.Request) {
	var connections []config.ActiveConnection
	if s.deps.ConfigMgr != nil {
		if cfg := s.deps.ConfigMgr.Get(); cfg != nil {
			connections = cfg.Connections
		}
	}
	activeByProfile := make(map[string]config.ActiveConnection, len(connections))
	for _, c := range connections {
		if c.Enabled {
			activeByProfile[c.Profile] = c
		}
	}

	caps := s.detectVPNCapabilities(r.Context())

	profiles := make([]vpnProfileView, 0)
	if s.deps.VPNStore != nil {
		if list, err := s.deps.VPNStore.List(); err == nil {
			for _, meta := range list {
				v := vpnProfileView{
					Name:     meta.Name,
					Endpoint: meta.Endpoint,
					Source:   "store",
				}
				var routeID uint32 = 1
				if c, ok := activeByProfile[meta.Name]; ok {
					v.Active = true
					v.RouteID = c.RouteID
					v.Backend = c.Backend
					routeID = c.RouteID
					if c.Relay != nil {
						v.RelayOn = c.Relay.Enabled
						v.RelayHost = c.Relay.Host
						v.RelayPort = c.Relay.Port
					}
				}
				if raw, gErr := s.deps.VPNStore.Get(meta.Name); gErr == nil {
					v.Details = inspectStoreProfile(raw, routeID)
				}
				profiles = append(profiles, v)
			}
		}
	}

	if s.deps.Platform != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		tunnels := s.deps.Platform.ListSystemTunnels(ctx)
		cancel()
		for i := range tunnels {
			tun := &tunnels[i]
			var routeID uint32 = 1
			isActive := false
			var rHost string
			var rPort uint16
			var rOn bool
			if c, ok := activeByProfile[tun.Name]; ok {
				isActive = true
				routeID = c.RouteID
				if c.Relay != nil {
					rOn = c.Relay.Enabled
					rHost = c.Relay.Host
					rPort = c.Relay.Port
				}
			}
			ep, det := inspectSystemTunnel(tun, routeID)
			profiles = append(profiles, vpnProfileView{
				Name:      tun.Name,
				Endpoint:  ep,
				Source:    "system",
				Backend:   "system",
				Active:    isActive,
				RouteID:   routeID,
				RelayHost: rHost,
				RelayPort: rPort,
				RelayOn:   rOn,
				Details:   det,
			})
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"profiles":     profiles,
		"connections":  connections,
		"capabilities": caps,
	})
}

func (s *Server) handleVPNProfileImport(w http.ResponseWriter, r *http.Request) {
	if s.deps.ConfigMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "config manager unavailable")
		return
	}
	var req struct {
		Name string `json:"name"`
		Raw  string `json:"raw"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	raw := strings.TrimSpace(req.Raw)
	tCfg, err := parsers.Parse(raw, s.log.Logger)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid AmneziaWG 3.1+ profile: "+err.Error())
		return
	}

	name := sanitizeProfileFilename(req.Name)
	dir := s.deps.ConfigMgr.Get().Payload.VPNProfilesDir
	if dir == "" {
		writeError(w, http.StatusInternalServerError, "vpn profiles dir not configured")
		return
	}
	if err := atomicfs.WriteFile(filepath.Join(dir, name), []byte(raw+"\n"), 0o600); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	resp := map[string]any{
		jsonKeyStatus: jsonStatusOK,
		"name":        name,
		"endpoint":    tCfg.Endpoint,
	}
	if tCfg.RelayHost != "" && tCfg.RelayPort > 0 {
		resp["relay_host"] = tCfg.RelayHost
		resp["relay_port"] = tCfg.RelayPort
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (s *Server) handleVPNActivePut(w http.ResponseWriter, r *http.Request) {
	if s.deps.ConfigMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "config manager unavailable")
		return
	}
	var req struct {
		Profile string              `json:"profile"`
		RouteID uint32              `json:"route_id"`
		Backend string              `json:"backend"` // "" | "auto" | "native" | "userspace"
		Relay   *config.RelayConfig `json:"relay"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	profile := strings.TrimSpace(req.Profile)
	if profile == "" {
		writeError(w, http.StatusBadRequest, "profile is required")
		return
	}
	if req.RouteID == 0 {
		req.RouteID = 1
	}
	backend := strings.ToLower(strings.TrimSpace(req.Backend))
	if backend != "" && backend != "auto" && backend != "native" && backend != "userspace" {
		writeError(w, http.StatusBadRequest, "invalid backend (expected auto|native|userspace)")
		return
	}
	if backend == "auto" {
		backend = ""
	}
	if err := req.Relay.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !s.vpnProfileExists(r.Context(), profile) {
		writeError(w, http.StatusBadRequest, "VPN profile not found in store or system tunnels")
		return
	}

	var prevProfile string
	var prevRelay *config.RelayConfig
	if curCfg := s.deps.ConfigMgr.Get(); curCfg != nil && len(curCfg.Connections) > 0 {
		prevProfile = curCfg.Connections[0].Profile
		prevRelay = curCfg.Connections[0].Relay
	}

	nextRelay := req.Relay
	restartRequired := true
	if strings.HasPrefix(profile, "Wireguard") && s.deps.Platform != nil {
		rCtx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		updated, rErr := s.deps.Platform.ApplySystemRelay(rCtx, profile, prevRelay, nextRelay)
		cancel()
		if rErr != nil {
			writeError(w, http.StatusBadGateway, rErr.Error())
			return
		}
		nextRelay = updated
		if prevProfile == profile {
			restartRequired = false
		}
	}

	if err := s.deps.ConfigMgr.Update(func(c *config.AmnisConfig) error {
		nextConn := config.ActiveConnection{
			ID: "default", Profile: profile, Interface: setup.InferSystemTunnelIface(profile),
			Backend: backend, Enabled: true, RouteID: req.RouteID, Relay: nextRelay,
		}
		if len(c.Connections) > 0 {
			if c.Connections[0].ID != "" {
				nextConn.ID = c.Connections[0].ID
			}
			nextConn.Failover = c.Connections[0].Failover
			c.Connections[0] = nextConn
		} else {
			c.Connections = []config.ActiveConnection{nextConn}
		}
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{jsonKeyStatus: jsonStatusOK, "profile": profile, "backend": backend, "restart_required": restartRequired})
}
