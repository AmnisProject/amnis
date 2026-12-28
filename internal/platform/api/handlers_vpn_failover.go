// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"errors"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/vpn"
)

func (s *Server) handleVPNFailoverGet(w http.ResponseWriter, _ *http.Request) {
	if s.deps.ConfigMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "config manager unavailable")
		return
	}
	var fo *config.FailoverConfig
	if cfg := s.deps.ConfigMgr.Get(); cfg != nil && len(cfg.Connections) > 0 {
		fo = cfg.Connections[0].Failover
	}
	if fo == nil {
		fo = &config.FailoverConfig{
			Mode:                config.FailoverModeRelayFallback,
			FailThreshold:       config.DefaultFailoverThreshold,
			CooldownSec:         config.DefaultFailoverCooldownSec,
			FailbackIntervalSec: config.DefaultFailbackIntervalSec,
		}
	}
	var state *vpn.FailoverState
	if s.deps.FailoverState != nil {
		state = s.deps.FailoverState()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"config": fo,
		"state":  state,
	})
}

func (s *Server) handleVPNFailoverPut(w http.ResponseWriter, r *http.Request) {
	if s.deps.ConfigMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "config manager unavailable")
		return
	}
	var req config.FailoverConfig
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Mode = strings.ToLower(strings.TrimSpace(req.Mode))
	req.BackupProfile = strings.TrimSpace(req.BackupProfile)
	if req.BackupProfile != "" && s.deps.VPNStore != nil {
		if _, err := s.deps.VPNStore.Get(req.BackupProfile); err != nil {
			if filepath.Ext(req.BackupProfile) == "" {
				withExt := filepath.Base(req.BackupProfile) + ".conf"
				if _, err2 := s.deps.VPNStore.Get(withExt); err2 == nil {
					req.BackupProfile = withExt
				} else {
					writeError(w, http.StatusBadRequest, "backup VPN profile not found in store: "+req.BackupProfile)
					return
				}
			} else {
				writeError(w, http.StatusBadRequest, "backup VPN profile not found in store: "+req.BackupProfile)
				return
			}
		} else {
			req.BackupProfile = filepath.Base(req.BackupProfile)
		}
	}

	if err := s.deps.ConfigMgr.Update(func(c *config.AmnisConfig) error {
		if len(c.Connections) == 0 {
			writeError(w, http.StatusConflict, "no active VPN connection configured")
			return errHandledResponse
		}
		if err := req.Validate(c.Connections[0].Profile, c.Connections[0].Relay); err != nil {
			return err
		}
		cp := req
		c.Connections[0].Failover = &cp
		return nil
	}); err != nil {
		if errors.Is(err, errHandledResponse) {
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		jsonKeyStatus:      jsonStatusOK,
		"config":           req,
		"restart_required": true,
	})
}

type sentinelAPIError string

func (e sentinelAPIError) Error() string { return string(e) }

const errHandledResponse sentinelAPIError = "handled"
