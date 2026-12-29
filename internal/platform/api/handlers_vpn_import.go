// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/AmnisProject/amnis/internal/platform/atomicfs"
	"github.com/AmnisProject/amnis/pkg/parsers"
)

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

	name, nameErr := validateProfileFilename(req.Name)
	if nameErr != nil {
		writeError(w, http.StatusBadRequest, nameErr.Error())
		return
	}
	dir := s.deps.ConfigMgr.Get().Payload.VPNProfilesDir
	if dir == "" {
		writeError(w, http.StatusInternalServerError, "vpn profiles dir not configured")
		return
	}
	dst := filepath.Join(dir, name)
	if _, statErr := os.Stat(dst); statErr == nil {
		writeError(w, http.StatusConflict, "VPN profile already exists: "+name)
		return
	}
	if err := atomicfs.WriteFile(dst, []byte(raw+"\n"), 0o600); err != nil {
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
