// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/core/setup"
	"github.com/AmnisProject/amnis/internal/core/ulm/catalog"
	"github.com/AmnisProject/amnis/internal/platform/atomicfs"
	"github.com/AmnisProject/amnis/pkg/parsers"
)

func (s *Server) handleSetupClaim(w http.ResponseWriter, r *http.Request) {
	if !s.limiter.Allow(r.RemoteAddr) {
		writeError(w, http.StatusTooManyRequests, "too many setup token attempts")
		return
	}
	var req struct {
		Token string `json:"token"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	sess, ok := s.auth.ClaimSetupToken(req.Token)
	if !ok {
		writeError(w, http.StatusUnauthorized, "invalid or expired setup token")
		return
	}
	setSessionCookie(w, &sess)
	writeJSON(w, http.StatusOK, map[string]any{jsonKeyStatus: jsonStatusOK, "is_setup": true})
}

func (s *Server) handleSetupAudit(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	var audit any
	plat := platform.DefaultPaths().Platform
	supportsSplitWiFi := plat == "keenetic"
	if s.deps.Platform != nil {
		audit = s.deps.Platform.AuditReport(ctx)
		info := s.deps.Platform.DeviceInfo(ctx)
		if info.Platform != "" {
			plat = info.Platform
		}
		supportsSplitWiFi = info.SupportsSplitWiFi
	}
	disc := s.collectSetupDiscovery(ctx)
	cat := catalog.MustLoad()
	writeJSON(w, http.StatusOK, map[string]any{
		"platform":            plat,
		"supports_split_wifi": supportsSplitWiFi,
		"default_bridge":      platform.DefaultPaths().DefaultBridge,
		"audit":               audit,
		"segments":            disc.Segments,
		"profiles":            disc.Profiles,
		"has_password":        disc.HasPassword,
		"current_bridge":      disc.CurrentBridge,
		"current_relay":       disc.CurrentRelay,
		"current_dns":         disc.CurrentDNS,
		"catalog":             cat.All(),
		"default_ulm_ids":     cat.DefaultEnabledIDs(),
		"default_web_port":    config.DefaultWebUIPort,
	})
}

func (s *Server) handleSetupValidateVPN(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Raw string `json:"raw"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	tCfg, err := parsers.Parse(strings.TrimSpace(req.Raw), s.log.Logger)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"valid": false, "error": err.Error()})
		return
	}
	resp := map[string]any{
		"valid":    true,
		"endpoint": tCfg.Endpoint,
		"protocol": tCfg.Protocol,
	}
	if tCfg.RelayHost != "" && tCfg.RelayPort > 0 {
		resp["relay_host"] = tCfg.RelayHost
		resp["relay_port"] = tCfg.RelayPort
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleSetupApply(w http.ResponseWriter, r *http.Request) {
	if s.deps.SetupSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "setup service unavailable")
		return
	}
	var req struct {
		Password         string        `json:"password"`
		Bridge           string        `json:"bridge"`
		SplitWiFi        *splitWiFiReq `json:"split_wifi"`
		VPNProfile       string        `json:"vpn_profile"`
		VPNRaw           string        `json:"vpn_raw"`
		Relay            string        `json:"relay"`
		ULMProviderIDs   []string      `json:"ulm_providers"`
		DisableIPv6      bool          `json:"disable_ipv6"`
		ForceDoH         bool          `json:"force_doh"`
		LocalDNSUpstream string        `json:"local_dns_upstream"`
		WebUIPort        int           `json:"webui_port"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var hash string
	var curCfg *config.AmnisConfig
	if s.deps.ConfigMgr != nil {
		curCfg = s.deps.ConfigMgr.Get()
	}
	if req.Password == "" && curCfg != nil && curCfg.WebUI.PasswordHash != "" {
		hash = curCfg.WebUI.PasswordHash
	} else {
		var hErr error
		hash, hErr = HashPassword(req.Password)
		if hErr != nil {
			writeError(w, http.StatusBadRequest, hErr.Error())
			return
		}
	}

	targetBridge := req.Bridge
	if req.SplitWiFi != nil && req.SplitWiFi.Enabled {
		br, swErr := s.provisionSplitWiFi(r.Context(), req.SplitWiFi)
		if swErr != nil {
			writeError(w, http.StatusBadRequest, swErr.Error())
			return
		}
		targetBridge = br
	}

	profileName := strings.TrimSpace(req.VPNProfile)
	if strings.TrimSpace(req.VPNRaw) != "" {
		if _, pErr := parsers.Parse(strings.TrimSpace(req.VPNRaw), s.log.Logger); pErr != nil {
			writeError(w, http.StatusBadRequest, "invalid AmneziaWG 3.1+ profile: "+pErr.Error())
			return
		}
		var nErr error
		profileName, nErr = validateProfileFilename(profileName)
		if nErr != nil {
			writeError(w, http.StatusBadRequest, nErr.Error())
			return
		}
		if s.deps.ConfigMgr != nil {
			dir := s.deps.ConfigMgr.Get().Payload.VPNProfilesDir
			if dir != "" {
				if wErr := atomicfs.WriteFile(filepath.Join(dir, profileName), []byte(strings.TrimSpace(req.VPNRaw)+"\n"), 0o600); wErr != nil {
					writeError(w, http.StatusInternalServerError, "save vpn profile failed: "+wErr.Error())
					return
				}
			}
		}
	}

	var relayCfg *config.RelayConfig
	if strings.TrimSpace(req.Relay) != "" {
		var rErr error
		relayCfg, rErr = config.ParseRelayEndpoint(req.Relay)
		if rErr != nil {
			writeError(w, http.StatusBadRequest, rErr.Error())
			return
		}
	}

	port := req.WebUIPort
	if port == 0 && s.deps.ConfigMgr != nil {
		port = s.deps.ConfigMgr.Get().WebUI.EffectivePort()
	}
	if port == 0 {
		port = config.DefaultWebUIPort
	}
	plan := &setup.Plan{
		Bridge:           targetBridge,
		VPNProfile:       profileName,
		Relay:            relayCfg,
		ULMProviderIDs:   req.ULMProviderIDs,
		DisableIPv6:      req.DisableIPv6,
		ForceDoH:         req.ForceDoH,
		LocalDNSUpstream: req.LocalDNSUpstream,
		WebUI: &config.WebUIConfig{
			Enabled:         true,
			BindInterface:   setup.NormalizeBridgeName(targetBridge),
			Port:            port,
			PasswordHash:    hash,
			SessionTTLHours: config.DefaultWebUISessionTTLHours,
		},
		DeployRuntime: true,
		StartService:  !s.deps.SetupMode,
	}

	res, err := s.deps.SetupSvc.Apply(r.Context(), plan)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	s.auth.ConsumeSetup()
	s.auth.RevokeAll()
	sess, err := s.auth.CreateSession(time.Duration(config.DefaultWebUISessionTTLHours) * time.Hour)
	if err == nil {
		setSessionCookie(w, &sess)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		jsonKeyStatus:   jsonStatusOK,
		"result":        res,
		"redirect_port": port,
	})

	if s.deps.OnSetupDone != nil {
		go s.deps.OnSetupDone()
	}
}

func validateProfileFilename(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "amnis-awg.conf", nil
	}
	if strings.Contains(trimmed, "..") || strings.ContainsAny(trimmed, `/\`) || strings.HasPrefix(trimmed, ".") {
		return "", errors.New("invalid profile name: path separators and '..' are not allowed")
	}
	for _, r := range trimmed {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' && r != '_' && r != '.' {
			return "", errors.New("invalid profile name: only letters, digits, '.', '-', '_' are allowed")
		}
	}
	if !strings.HasSuffix(trimmed, ".conf") && !strings.HasSuffix(trimmed, ".vpn") {
		trimmed += ".conf"
	}
	return trimmed, nil
}
